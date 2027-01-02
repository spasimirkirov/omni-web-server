//go:build !windows

package main

import "os"

func protectDir(dir string) error { return os.Chmod(dir, 0o700) }

func cmdProtect(root string) error { return nil }

// checkSigned: MySQL is downloaded only on Windows.
func checkSigned(dir, publisher string) error { return nil }

// Linux has no helper: the hosts file is written directly or not at all.
func askHelper(root string, req helperRequest, done func() bool) bool { return false }

func cmdHelper(args []string) error { return nil }

func cmdHelperInstall(root string) error { return nil }

func cmdHelperRemove() error { return nil }
