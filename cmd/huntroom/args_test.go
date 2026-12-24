package main

import (
	"reflect"
	"testing"
)

func TestRewriteArgs(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "topics alias", in: []string{"-ct", "--help"}, want: []string{"topics", "--help"}},
		{name: "legacy help", in: []string{"-help"}, want: []string{"--help"}},
		{name: "short help unchanged", in: []string{"-h"}, want: []string{"-h"}},
		{name: "only first argument is rewritten", in: []string{"new", "-help"}, want: []string{"new", "-help"}},
		{name: "normal command unchanged", in: []string{"new", "acme"}, want: []string{"new", "acme"}},
		{name: "empty", in: nil, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewriteArgs(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("rewriteArgs(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
