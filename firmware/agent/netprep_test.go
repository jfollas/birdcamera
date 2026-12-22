package main

import "testing"

func TestUsableDNS(t *testing.T) {
	for in, want := range map[string]string{
		"253.182.214.144:53": "1.1.1.1:53", // seen on the camera, 2026-12-22
		"192.168.1.1:53":   "192.168.1.1:53",
		"8.8.8.8:53":         "8.8.8.8:53",
		"[fdb6:d690::1]:53":  "[fdb6:d690::1]:53",
	} {
		if got := usableDNS(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}
