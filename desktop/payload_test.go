package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestCASFormEncoding(t *testing.T) {
	// Synthetic interoperability fixture from Node crypto, UTF-8 and special characters.
	const expected = "cPLM5xbW03WX5LoX5cVZeRmRKuFaP6ayYvsH3zDU3uH8/IIGXPye4iNqlE+NYUUyCLsDVT5tR0RHyP3BS/TtZeNk+yCIr9F0Pn4k2Ayz/cDQAOxyyHK0/r4t1wKrK3tz"
	value, e := casPayload(" 0123456789abcdef ", "校园 +@%&= test", strings.Repeat("A", 64), "ABCDEFGHJKMNPQRS")
	if e != nil || value != expected {
		t.Fatal("CAS payload mismatch")
	}
	v, err := url.ParseQuery(url.Values{"password": {value}}.Encode())
	if err != nil || v.Get("password") != expected {
		t.Fatal("form encoding mismatch")
	}
	for _, n := range []int{64, 16} {
		s := casRandom(n)
		if len(s) != n || strings.Trim(s, casAlphabet) != "" {
			t.Fatal("CAS random text format")
		}
	}
}
