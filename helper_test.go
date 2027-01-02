package main

import "testing"

// Any program of the user can ask the helper, so it must not take real names.
func TestHelperRequest(t *testing.T) {
	for h, ok := range map[string]bool{
		"blog.test": true, "www.blog.test": true, "a-b.local": true,
		"google.com": false, "www.bank.bg": false, "test": false, "blog.test\n1.2.3.4 google.com": false,
		"blog.test 1.2.3.4": false, "Blog.test": false, "": false, "-a.test": false, "блог.test": false, "a.test.": false,
	} {
		if err := (helperRequest{Hosts: &[]string{"ok.test", h}}).check(); (err == nil) != ok {
			t.Errorf("host %q: %v", h, err)
		}
	}
	for r, ok := range map[string]bool{"": true, ".test": true, ".com": false, ".": false, ".test'; calc": false, ".a.test": false} {
		if err := (helperRequest{Resolver: &r}).check(); (err == nil) != ok {
			t.Errorf("resolver %q: %v", r, err)
		}
	}
}
