package cptunnelcore

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"time"
)

// CertBundle holds the deterministic ECDSA P-256 certificates derived from the
// tunnel's shared secret so Iran and Kharej establish mutually authenticated
// CP-Tunnel links and verified XHTTP TLS sessions without copying PEM blobs.
type CertBundle struct {
	CAPEM         []byte
	UploadCertPEM []byte
	UploadKeyPEM  []byte
	ExitCertPEM   []byte
	ExitKeyPEM    []byte
	PublicCertPEM []byte
	PublicKeyPEM  []byte
	UUID          string
	Path          string
}

type deterministicECDSASigner struct {
	key *ecdsa.PrivateKey
}

func (s deterministicECDSASigner) Public() crypto.PublicKey { return &s.key.PublicKey }

func (s deterministicECDSASigner) Sign(_ io.Reader, digest []byte, _ crypto.SignerOpts) ([]byte, error) {
	curve := elliptic.P256()
	n := curve.Params().N
	nMinusOne := new(big.Int).Sub(n, big.NewInt(1))
	halfN := new(big.Int).Rsh(n, 1)

	dBytes := make([]byte, 32)
	s.key.D.FillBytes(dBytes)

	z := new(big.Int).SetBytes(digest)
	if len(digest) > 32 {
		z = new(big.Int).SetBytes(digest[:32])
	}

	for counter := uint32(0); counter < 1000; counter++ {
		mac := hmac.New(sha256.New, dBytes)
		mac.Write([]byte("cptunnel-ecdsa-nonce-v1:"))
		mac.Write(digest)
		mac.Write([]byte{byte(counter >> 24), byte(counter >> 16), byte(counter >> 8), byte(counter)})
		kSeed := mac.Sum(nil)

		k := new(big.Int).SetBytes(kSeed)
		k.Mod(k, nMinusOne)
		k.Add(k, big.NewInt(1))

		kBytes := make([]byte, 32)
		k.FillBytes(kBytes)
		kECDH, err := ecdh.P256().NewPrivateKey(kBytes)
		if err != nil {
			continue
		}
		pub := kECDH.PublicKey().Bytes()
		if len(pub) != 65 || pub[0] != 4 {
			continue
		}
		r := new(big.Int).SetBytes(pub[1:33])
		r.Mod(r, n)
		if r.Sign() == 0 {
			continue
		}

		kInv := new(big.Int).ModInverse(k, n)
		if kInv == nil {
			continue
		}
		sigS := new(big.Int).Mul(r, s.key.D)
		sigS.Add(sigS, z)
		sigS.Mul(sigS, kInv)
		sigS.Mod(sigS, n)
		if sigS.Sign() == 0 {
			continue
		}
		if sigS.Cmp(halfN) > 0 {
			sigS.Sub(n, sigS)
		}
		return asn1.Marshal(struct {
			R, S *big.Int
		}{r, sigS})
	}
	return nil, errors.New("could not derive ECDSA signature nonce")
}

func deriveECDSAKey(token, label string) (*ecdsa.PrivateKey, error) {
	curve := elliptic.P256()
	nMinusOne := new(big.Int).Sub(curve.Params().N, big.NewInt(1))
	h := sha256.Sum256([]byte("cptunnel-key-v1:" + token + ":" + label))
	d := new(big.Int).SetBytes(h[:])
	d.Mod(d, nMinusOne)
	d.Add(d, big.NewInt(1))

	dBytes := make([]byte, 32)
	d.FillBytes(dBytes)
	kECDH, err := ecdh.P256().NewPrivateKey(dBytes)
	if err != nil {
		return nil, err
	}
	pub := kECDH.PublicKey().Bytes()
	if len(pub) != 65 || pub[0] != 4 {
		return nil, errors.New("invalid P-256 public key encoding")
	}
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: curve,
			X:     new(big.Int).SetBytes(pub[1:33]),
			Y:     new(big.Int).SetBytes(pub[33:65]),
		},
		D: d,
	}, nil
}

func deriveSerial(token, label string) *big.Int {
	h := sha256.Sum256([]byte("cptunnel-serial-v1:" + token + ":" + label))
	h[0] &= 0x7f
	h[0] |= 0x01
	return new(big.Int).SetBytes(h[:16])
}

func encodeCertPEM(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func encodeECKeyPEM(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}

// DeriveUUID produces a deterministic canonical RFC 4122 v4 UUID from token.
func DeriveUUID(token string) string {
	h := sha256.Sum256([]byte("cptunnel-uuid-v1:" + token))
	h[6] = (h[6] & 0x0f) | 0x40
	h[8] = (h[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// DerivePath produces a deterministic private XHTTP route matching CP-Tunnel's /connect/<hex> rule.
func DerivePath(token string) string {
	h := sha256.Sum256([]byte("cptunnel-path-v1:" + token))
	return "/connect/" + hex.EncodeToString(h[:16])
}

// DeriveCerts generates deterministic CA, mTLS upload/exit certificates, and
// public TLS server certificate from the shared token, SNI, and Kharej IP.
func DeriveCerts(token, sni, kharejHost string) (CertBundle, error) {
	if !tokenPattern.MatchString(token) {
		return CertBundle{}, errors.New("CP-Tunnel requires a 64-character hexadecimal token")
	}
	if sni == "" {
		sni = DefaultSNI
	}
	// Fixed deterministic 25-year validity window so Iran and Kharej generate
	// bit-for-bit identical certificates regardless of clock skew.
	notBefore := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	notAfter := time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC)

	caKey, err := deriveECDSAKey(token, "ca")
	if err != nil {
		return CertBundle{}, err
	}
	caSigner := deterministicECDSASigner{key: caKey}
	caTmpl := &x509.Certificate{
		SerialNumber:          deriveSerial(token, "ca"),
		Subject:               pkix.Name{CommonName: "CP Tunnel private link"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	caDER, err := x509.CreateCertificate(nil, caTmpl, caTmpl, &caKey.PublicKey, caSigner)
	if err != nil {
		return CertBundle{}, err
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return CertBundle{}, err
	}

	makeLeaf := func(label, cn string, dnsNames []string, ips []net.IP, eku []x509.ExtKeyUsage) ([]byte, []byte, error) {
		leafKey, err := deriveECDSAKey(token, label)
		if err != nil {
			return nil, nil, err
		}
		tmpl := &x509.Certificate{
			SerialNumber:          deriveSerial(token, label),
			Subject:               pkix.Name{CommonName: cn},
			NotBefore:             notBefore,
			NotAfter:              notAfter,
			KeyUsage:              x509.KeyUsageDigitalSignature,
			ExtKeyUsage:           eku,
			BasicConstraintsValid: true,
			DNSNames:              dnsNames,
			IPAddresses:           ips,
		}
		der, err := x509.CreateCertificate(nil, tmpl, caCert, &leafKey.PublicKey, caSigner)
		if err != nil {
			return nil, nil, err
		}
		keyPEM, err := encodeECKeyPEM(leafKey)
		if err != nil {
			return nil, nil, err
		}
		return encodeCertPEM(der), keyPEM, nil
	}

	upCert, upKey, err := makeLeaf("upload", "cp-upload.internal", []string{"cp-upload.internal"}, nil,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth})
	if err != nil {
		return CertBundle{}, err
	}
	exCert, exKey, err := makeLeaf("exit", "cp-exit.internal", []string{"cp-exit.internal"}, nil,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth})
	if err != nil {
		return CertBundle{}, err
	}

	pubDNS := []string{sni}
	if sni != "localhost" {
		pubDNS = append(pubDNS, "localhost")
	}
	pubIPs := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if ip := net.ParseIP(kharejHost); ip != nil {
		pubIPs = append(pubIPs, ip)
	}
	pubCert, pubKey, err := makeLeaf("public:"+sni, sni, pubDNS, pubIPs, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
	if err != nil {
		return CertBundle{}, err
	}

	return CertBundle{
		CAPEM:         encodeCertPEM(caDER),
		UploadCertPEM: upCert,
		UploadKeyPEM:  upKey,
		ExitCertPEM:   exCert,
		ExitKeyPEM:    exKey,
		PublicCertPEM: pubCert,
		PublicKeyPEM:  pubKey,
		UUID:          DeriveUUID(token),
		Path:          DerivePath(token),
	}, nil
}
