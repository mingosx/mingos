package p

import (
	"os"
	"os/user"
	"strings"
	"testing"
	"time"
)

// Read during package initialisation, i.e. before TestMain (and so before
// the TestMain seal) runs: only the -exec layer can have cleaned these.
var (
	initHome         = os.Getenv("HOME")
	initLeak, leaked = os.LookupEnv(leakName)
	initEnviron      = os.Environ()
)

// TestEnvSealedFromInit passes only when, from the first instruction of the
// test process, HOME is not the entry's own home and the extra variable
// given to the entry is invisible.
func TestEnvSealedFromInit(t *testing.T) {
	if initHome == "" {
		t.Errorf("HOME was empty at package init; want a sandbox home from the -exec layer")
	}
	if initHome == fakeHome || strings.HasPrefix(initHome, fakeHome+string(os.PathSeparator)) {
		t.Errorf("HOME at package init = %q is the entry's own home %q", initHome, fakeHome)
	}
	if u, err := user.Current(); err == nil && u.HomeDir != "" &&
		(initHome == u.HomeDir || strings.HasPrefix(initHome, u.HomeDir+string(os.PathSeparator))) {
		t.Errorf("HOME at package init = %q is the account's real home %q; want a sandbox", initHome, u.HomeDir)
	}
	if leaked {
		t.Errorf("%s visible at package init (%q); want only whitelisted variables", leakName, initLeak)
	}
	for _, kv := range initEnviron {
		if strings.Contains(kv, leakValue) {
			t.Errorf("environment entry %q at package init carries the leaked value", kv)
		}
	}
}

// TestRecordZone writes the zone the test process uses, so the outer test
// can compare runs started under different host time zones.
func TestRecordZone(t *testing.T) {
	name, offset := time.Now().Zone()
	line := name + " " + time.Duration(offset*int(time.Second)).String() + "\n"
	if err := os.WriteFile(zoneFile, []byte(line), 0o644); err != nil {
		t.Fatalf("write zone file: %v", err)
	}
}

// TestSentinelFails always fails, so the outer test can tell that this
// package's outcomes were really observed.
func TestSentinelFails(t *testing.T) {
	t.Fatal("sentinel: always fails")
}
