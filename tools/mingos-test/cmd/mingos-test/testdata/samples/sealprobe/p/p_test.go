package p

import (
	"os"
	"os/user"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
)

// Read during package initialisation, i.e. before TestMain (and so before
// the TestMain seal) runs: only the -exec layer can have cleaned these.
var (
	initHome         = os.Getenv("HOME")
	initLeak, leaked = os.LookupEnv(leakName)
	initEnviron      = os.Environ()
	initZone         = zoneNow()
)

// zoneNow renders the zone the process uses right now; called at package
// init, time.Local reflects the TZ the -exec layer handed over.
func zoneNow() string {
	name, offset := time.Now().Zone()
	return name + " " + time.Duration(offset*int(time.Second)).String()
}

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

// TestRecordZone writes the zone the test process had at package init (so
// before TestMain could pin anything), so the outer test can compare runs
// started under different host time zones.
func TestRecordZone(t *testing.T) {
	if err := os.WriteFile(zoneFile, []byte(initZone+"\n"), 0o644); err != nil {
		t.Fatalf("write zone file: %v", err)
	}
}

// TestZonePinnedFromInit passes only when, already at package init, the
// process used the zone the sealing module names (its single source).
func TestZonePinnedFromInit(t *testing.T) {
	loc, err := time.LoadLocation(testseal.Zone)
	if err != nil {
		t.Fatalf("load %s: %v", testseal.Zone, err)
	}
	name, offset := time.Now().In(loc).Zone()
	if want := name + " " + time.Duration(offset*int(time.Second)).String(); initZone != want {
		t.Errorf("zone at package init = %q; want the pinned %s (%q)", initZone, testseal.Zone, want)
	}
}

// TestSentinelFails always fails, so the outer test can tell that this
// package's outcomes were really observed.
func TestSentinelFails(t *testing.T) {
	t.Fatal("sentinel: always fails")
}
