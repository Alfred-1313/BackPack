package paqetcore

import (
	"encoding/hex"
	"errors"
	"net"
	"strconv"

	"github.com/backpack/backpack/config"
)

func validatePeerProbe(c config.PaqetConfig, forwards []Forward) error {
	if c.Options.ProbePort == 0 {
		return nil
	}
	key, err := hex.DecodeString(c.Key)
	if err != nil || len(key) != 32 {
		return errors.New("Paqet health checks require a newly issued Setup key")
	}
	if c.Cipher == "none" || c.Cipher == "null" || c.Cipher == "xor" {
		return errors.New("choose an encrypted Paqet cipher before switching Kharej")
	}
	port := strconv.Itoa(int(c.Options.ProbePort))
	for _, f := range forwards {
		_, listen, _ := net.SplitHostPort(f.Listen)
		if listen == port && f.Protocol == "tcp" {
			return errors.New("the Paqet health port overlaps a forwarded port")
		}
	}
	return nil
}
