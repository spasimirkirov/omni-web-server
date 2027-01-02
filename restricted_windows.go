//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"os/user"
	"sync"
	"syscall"
	"unsafe"
)

var (
	advapi32                  = syscall.NewLazyDLL("advapi32.dll")
	procCreateRestrictedToken = advapi32.NewProc("CreateRestrictedToken")
	procSetTokenInformation   = advapi32.NewProc("SetTokenInformation")
	procStringToDescriptor    = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procGetDescriptorDacl     = advapi32.NewProc("GetSecurityDescriptorDacl")
)

// withoutAdmin starts the program without administrator rights when Omni Web
// Server has them.
func withoutAdmin(cmd *exec.Cmd) error {
	if !isAdmin() {
		return nil
	}
	token, err := restrictedToken()
	if err != nil {
		return fmt.Errorf("giving up the administrator rights: %v", err)
	}
	cmd.SysProcAttr.Token = token
	return nil
}

// restrictedToken is this user without the groups of administrators and without
// special privileges, the way PostgreSQL's own pg_ctl does it. It is made once:
// every start of the program can use the same one.
var restrictedToken = sync.OnceValues(newRestrictedToken)

func newRestrictedToken() (syscall.Token, error) {
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, err
	}
	var own syscall.Token
	if err := syscall.OpenProcessToken(self, syscall.TOKEN_ALL_ACCESS, &own); err != nil {
		return 0, err
	}
	defer own.Close()
	var drop [2]syscall.SIDAndAttributes
	for i, s := range []string{"S-1-5-32-544", "S-1-5-32-547"} { // Administrators, Power Users
		if drop[i].Sid, err = syscall.StringToSid(s); err != nil {
			return 0, err
		}
	}
	const disableMaxPrivilege = 1
	var token syscall.Token
	if r, _, err := procCreateRestrictedToken.Call(uintptr(own), disableMaxPrivilege, uintptr(len(drop)), uintptr(unsafe.Pointer(&drop[0])),
		0, 0, 0, 0, uintptr(unsafe.Pointer(&token))); r == 0 {
		return 0, err
	}
	if err := ownerMayOpen(token); err != nil {
		token.Close()
		return 0, err
	}
	return token, nil
}

// ownerMayOpen lets the processes of the token open what they create. An
// administrator's default allows only administrators and Windows.
func ownerMayOpen(token syscall.Token) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	sddl, err := syscall.UTF16PtrFromString("D:(A;;GA;;;SY)(A;;GA;;;" + u.Uid + ")")
	if err != nil {
		return err
	}
	var sd syscall.Handle
	if r, _, err := procStringToDescriptor.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&sd)), 0); r == 0 {
		return err
	}
	defer syscall.LocalFree(sd)
	var present, byDefault int32
	var dacl uintptr
	if r, _, err := procGetDescriptorDacl.Call(uintptr(sd), uintptr(unsafe.Pointer(&present)), uintptr(unsafe.Pointer(&dacl)), uintptr(unsafe.Pointer(&byDefault))); r == 0 {
		return err
	}
	const tokenDefaultDacl = 6
	if r, _, err := procSetTokenInformation.Call(uintptr(token), tokenDefaultDacl, uintptr(unsafe.Pointer(&dacl)), unsafe.Sizeof(dacl)); r == 0 {
		return err
	}
	return nil
}
