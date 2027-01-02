//go:build !windows

package main

import "os"

func protectDir(dir string) error { return os.Chmod(dir, 0o700) }

func cmdProtect(root string) error { return nil }

// checkSigned: MySQL is downloaded only on Windows.
func checkSigned(dir, publisher string) error { return nil }
