package main

import (
	"fmt"
	"regexp"
	"strings"
)

// The helper does the two things that need administrator rights, the hosts file
// and the DNS rule, so that the server itself runs without them. The installer
// puts a copy of ows.exe in Program Files, where only administrators can change
// it, and a scheduled task runs it as Windows when the server asks.
//
// Any program of the user can ask too, so a request can only point names of
// this PC (see helperSuffixes) to this PC, and remove them again. Everything
// else still goes through a Windows prompt.

type helperRequest struct {
	Hosts    *[]string `json:"hosts,omitempty"`    // the whole managed block
	Resolver *string   `json:"resolver,omitempty"` // ".test", "" removes the rule
}

// helperSuffixes never belong to a site on the internet.
var helperSuffixes = []string{"test", "local", "localhost", "internal", "invalid", "example", "lan", "home"}

var helperHostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+([a-z]+)$`)

func (r helperRequest) check() error {
	if r.Hosts != nil {
		if len(*r.Hosts) > 2000 {
			return fmt.Errorf("too many names")
		}
		for _, h := range *r.Hosts {
			m := helperHostRe.FindStringSubmatch(h)
			if m == nil || len(h) > 253 || !contains(helperSuffixes, m[3]) {
				return fmt.Errorf("%q is not a name for this PC", h)
			}
		}
	}
	if r.Resolver != nil && *r.Resolver != "" && !contains(helperSuffixes, strings.TrimPrefix(*r.Resolver, ".")) {
		return fmt.Errorf("%q is not a suffix for this PC", *r.Resolver)
	}
	return nil
}
