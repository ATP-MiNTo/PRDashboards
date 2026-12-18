//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestCheckPathACLAcceptsAPrivateDirAndRefusesAnOpenOne(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls", dir, "/inheritance:r", "/grant:r", os.Getenv("USERNAME")+":(OI)(CI)F",
		"/grant:r", "SYSTEM:(OI)(CI)F", "/grant:r", "Administrators:(OI)(CI)F").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	if err := checkPathACL(dir); err != nil {
		t.Fatalf("private dir refused: %v", err)
	}
	if out, err := exec.Command("icacls", dir, "/grant", "Everyone:(OI)(CI)R").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	if err := checkPathACL(dir); err == nil {
		t.Fatal("a dir readable by Everyone was accepted")
	}
}

func TestCheckPathACLNamesTheOtherAccounts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls", dir, "/inheritance:r", "/grant:r", os.Getenv("USERNAME")+":(OI)(CI)F",
		"/grant:r", "SYSTEM:(OI)(CI)F", "/grant:r", "Administrators:(OI)(CI)F",
		"/grant", "*S-1-5-32-545:(OI)(CI)R").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v %s", err, out)
	}
	sid, err := windows.StringToSid("S-1-5-32-545")
	if err != nil {
		t.Fatal(err)
	}
	account, domain, _, err := sid.LookupAccount("")
	if err != nil {
		t.Fatal(err)
	}
	err = checkPathACL(dir)
	if err == nil {
		t.Fatal("a dir readable by Users was accepted")
	}
	if want := domain + `\` + account; !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "S-1-5-32-545") {
		t.Fatalf("error does not name %s: %v", want, err)
	}
	if !strings.Contains(err.Error(), "icacls") {
		t.Fatalf("error does not give the icacls fix: %v", err)
	}
}
