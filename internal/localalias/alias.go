package localalias

import (
	"context"
	"net"
	"regexp"
	"time"
)

var valid = regexp.MustCompile("(?i)^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,63}$")

// Only accept local aliases. Callers always dial the literal loopback address.
func Valid(host string) bool {
	if len(host) > 253 || !valid.MatchString(host) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if ip != "127.0.0.1" {
			return false
		}
	}
	return true
}
