package cli

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want options
	}{
		{nil, options{action: "run", directory: "."}},
		{[]string{"--version"}, options{action: "version", directory: "."}},
		{[]string{"--", "--version"}, options{action: "run", directory: ".", piArgs: []string{"--version"}}},
		{[]string{"--", "--continue"}, options{action: "run", directory: ".", piArgs: []string{"--continue"}}},
		{[]string{"--sync", "a b", "--", "--help", ""}, options{action: "sync", directory: "a b", piArgs: []string{"--help", ""}}},
		{[]string{"--rm", "--volumes", "repo"}, options{action: "rm", directory: "repo", volumes: true}},
	} {
		got, err := parse(tc.args)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parse(%q) = %+v, %v; want %+v", tc.args, got, err, tc.want)
		}
	}
	for _, args := range [][]string{
		{"--version", "."}, {"--version", "--"}, {"--version", "--help"},
		{"--help", "."}, {"--continue"}, {"a", "b"}, {"--shell", "--"},
		{"--sync-only", "--", "x"}, {"--rm", ".", "--volumes"}, {"--volumes"},
	} {
		if _, err := parse(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
