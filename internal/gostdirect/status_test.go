package gostdirect

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProbeInstalledGOSTCores(t *testing.T) {
	if os.Getenv("BP_TEST_INSTALLED_GOST") != "1" {
		t.Skip("requires the installed Linux GOST cores")
	}
	for _, version := range []int{2, 3} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			dir := t.TempDir()
			instance := filepath.Join(dir, "test")
			if err := os.Mkdir(instance, 0700); err != nil {
				t.Fatal(err)
			}
			key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "GOST test"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
			der, _ := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
			kb, _ := x509.MarshalECPrivateKey(key)
			cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
			pk := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
			os.WriteFile(filepath.Join(instance, "cert.pem"), cert, 0600)
			os.WriteFile(filepath.Join(instance, "key.pem"), pk, 0600)
			echo, _ := net.Listen("tcp4", "127.0.0.1:0")
			defer echo.Close()
			go func() {
				for {
					c, e := echo.Accept()
					if e != nil {
						return
					}
					go func() { defer c.Close(); io.Copy(c, c) }()
				}
			}()
			listen, _ := net.Listen("tcp4", "127.0.0.1:0")
			addr := listen.Addr().String()
			listen.Close()
			password := strings.Repeat("A", 40)
			var doc any
			binary := "/usr/local/lib/backpack/helpers/gost/v3.2.6-amd64/gost"
			if version == 2 {
				binary = "/usr/local/lib/backpack/helpers/gost-v2/v2.12.0-amd64/gost"
				doc = map[string]any{"ServeNodes": []string{"relay+tls://backpack:" + password + "@" + addr + "?cert=" + filepath.Join(instance, "cert.pem") + "&key=" + filepath.Join(instance, "key.pem") + "&whitelist=tcp:" + echo.Addr().String()}}
			} else {
				doc = map[string]any{"services": []any{map[string]any{"name": "test", "addr": addr, "listener": map[string]any{"type": "tls", "tls": map[string]string{"certFile": filepath.Join(instance, "cert.pem"), "keyFile": filepath.Join(instance, "key.pem")}}, "handler": map[string]any{"type": "relay", "auth": map[string]string{"username": "backpack", "password": password}}, "forwarder": map[string]any{"nodes": []any{map[string]string{"name": "target", "addr": echo.Addr().String()}}}}}}
			}
			body, _ := json.Marshal(doc)
			cfg := filepath.Join(instance, "gost.json")
			os.WriteFile(cfg, body, 0600)
			cmd := exec.Command(binary, "-C", cfg)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { cmd.Process.Kill(); cmd.Wait() }()
			status, err := ReadStatus(dir, "test")
			if err != nil {
				t.Fatal(err)
			}
			var probeErr error
			for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
				_, probeErr = Probe(context.Background(), status)
				if probeErr == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if probeErr != nil {
				t.Fatal(probeErr)
			}
			status.ServerName = "wrong.example"
			if _, err := Probe(context.Background(), status); err == nil {
				t.Fatal("accepted the wrong relay certificate identity")
			}
		})
	}
}
