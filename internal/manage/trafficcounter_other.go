//go:build !linux

package manage

import "errors"

func openTrafficCounter(string, int, int, *connTestCase) (trafficCounter, error) {
	return nil, errors.New("IP measurement requires Linux")
}
