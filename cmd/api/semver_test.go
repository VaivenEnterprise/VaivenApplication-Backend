package main

import "testing"

func TestResolveSemver(t *testing.T) {
	cases := []struct{ injected, env, want string }{
		{"1.2.3", "9.9.9", "1.2.3"},
		{"", "1.0.0", "1.0.0"},
		{"", "", ""},
		{"", "dev", ""},
		{"v1.0.0", "", ""},
		{"01.0.0", "", ""},
		{"bad", "2.0.0-rc.1", "2.0.0-rc.1"},
		{"", "1.0.0+build.5", "1.0.0+build.5"},
	}
	for _, tc := range cases {
		if got := resolveSemver(tc.injected, tc.env); got != tc.want {
			t.Errorf("resolveSemver(%q, %q) = %q, want %q", tc.injected, tc.env, got, tc.want)
		}
	}
}
