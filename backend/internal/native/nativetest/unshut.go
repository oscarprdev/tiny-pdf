//go:build linux || darwin

package nativetest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"tinypdf/internal/native"
)

// Nobody is the user Unshut runs LibreOffice as when the tests are root's.
const Nobody = 65534

// Trusting is a profile of LibreOffice that lets every document do what it wants.
const Trusting = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="SecureURL" oor:op="fuse"><value><it>file:///</it></value></prop></item>
<item oor:path="/org.openoffice.Office.Writer/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>0</value></prop></item>
</oor:items>
`

// Lend gives a folder of t.TempDir and files in it to the user that Unshut runs as.
func Lend(t testing.TB, dir string, files ...string) {
	t.Helper()
	if err := os.Chmod(filepath.Dir(dir), 0o711); err != nil { // the way to it is root's
		t.Fatal(err)
	}
	for _, name := range append(files, dir) {
		if err := os.Chown(name, Nobody, Nobody); err != nil {
			t.Fatal(err)
		}
	}
}

// Unshut makes a PDF of a document with a trusting LibreOffice and no sandbox, to show
// that it does ask for what the document links to.
func Unshut(t testing.TB, name string, data []byte) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(dir, "profile", "user")
	if err := os.MkdirAll(profile, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "registrymodifications.xcu"), []byte(Trusting), 0o644); err != nil {
		t.Fatal(err)
	}
	var program string
	for _, p := range (native.LibreOffice{}).Paths() {
		if _, err := os.Stat(p); err == nil && program == "" {
			program = p
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "-env:UserInstallation=file://"+dir+"/profile", "--headless", "--convert-to", "pdf", "--outdir", dir, filepath.Join(dir, name))
	cmd.Env = append(os.Environ(), "HOME="+dir, "SAL_USE_VCLPLUGIN=svp")
	cmd.WaitDelay = time.Second // it may leave a child behind that holds its output
	if os.Getuid() == 0 {
		// As root it writes to the folders of the system, and leaves files there
		// that keep it from starting for anybody else.
		Lend(t, dir, filepath.Join(dir, name), filepath.Dir(profile), profile, filepath.Join(profile, "registrymodifications.xcu"))
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: Nobody, Gid: Nobody}}
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("outside: %v %s", err, out)
	}
	made, _ := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+".pdf"))
	return made
}
