//go:build live

package muumuu

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/libdns/libdns"
)

// TestLive runs a create, read and delete round trip against the real Muumuu
// Domain API.
//
// It runs only when the environment variables MUUMUU_PAT and MUUMUU_TEST_ZONE
// are set. Example:
//
//	MUUMUU_PAT=... MUUMUU_TEST_ZONE=example.com go test -tags live -run TestLive ./...
//
// The records it creates are named _libdns-test-<random> and are always
// removed at the end.
func TestLive(t *testing.T) {
	token, zone := os.Getenv("MUUMUU_PAT"), os.Getenv("MUUMUU_TEST_ZONE")
	if token == "" || zone == "" {
		t.Skip("MUUMUU_PAT and MUUMUU_TEST_ZONE are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &Provider{APIToken: token}

	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	name := "_libdns-test-" + hex.EncodeToString(buf)
	a, b := libdns.TXT{Name: name, Text: "libdns-muumuu live test a"}, libdns.TXT{Name: name, Text: "libdns-muumuu live test b"}

	t.Cleanup(func() {
		// Do not leave records with this name behind, even on failure.
		if _, err := p.DeleteRecords(context.Background(), zone, []libdns.Record{libdns.RR{Name: name, Type: "TXT"}}); err != nil {
			t.Errorf("cleanup failed (remove %s manually): %v", name, err)
		}
	})

	if _, err := p.AppendRecords(ctx, zone, []libdns.Record{a, b}); err != nil {
		t.Fatalf("AppendRecords: %v", err)
	}
	// Appending the same value again treats the 409 as the existing record.
	if out, err := p.AppendRecords(ctx, zone, []libdns.Record{a}); err != nil || len(out) != 1 {
		t.Fatalf("AppendRecords (again): %v, %d records", err, len(out))
	}
	count := func() int {
		recs, err := p.GetRecords(ctx, zone)
		if err != nil {
			t.Fatalf("GetRecords: %v", err)
		}
		n := 0
		for _, r := range recs {
			if r.RR().Name == name {
				n++
			}
		}
		return n
	}
	if n := count(); n != 2 {
		t.Fatalf("records after append = %d, want 2", n)
	}
	if _, err := p.DeleteRecords(ctx, zone, []libdns.Record{a}); err != nil {
		t.Fatalf("DeleteRecords: %v", err)
	}
	if n := count(); n != 1 {
		t.Fatalf("records after delete = %d, want 1", n)
	}
	if _, err := p.SetRecords(ctx, zone, []libdns.Record{libdns.TXT{Name: name, Text: "libdns-muumuu live test c"}}); err != nil {
		t.Fatalf("SetRecords: %v", err)
	}
	if n := count(); n != 1 {
		t.Fatalf("records after set = %d, want 1", n)
	}
}

// TestLivePatch checks the two SetRecords paths that rewrite an existing record
// with PATCH against the real API: replacing a CNAME target, and changing only
// the priority of an MX record. It uses names of the form
// _libdns-test-<random>-cname and _libdns-test-<random>-mx and removes them at
// the end.
func TestLivePatch(t *testing.T) {
	token, zone := os.Getenv("MUUMUU_PAT"), os.Getenv("MUUMUU_TEST_ZONE")
	if token == "" || zone == "" {
		t.Skip("MUUMUU_PAT and MUUMUU_TEST_ZONE are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	p := &Provider{APIToken: token}

	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	base := "_libdns-test-" + hex.EncodeToString(buf)
	cname, mx := base+"-cname", base+"-mx"

	t.Cleanup(func() {
		for _, r := range []libdns.Record{libdns.RR{Name: cname, Type: "CNAME"}, libdns.RR{Name: mx, Type: "MX"}} {
			if _, err := p.DeleteRecords(context.Background(), zone, []libdns.Record{r}); err != nil {
				t.Errorf("cleanup failed (remove %s manually): %v", r.RR().Name, err)
			}
		}
	})

	// find returns the records with the given name and type.
	find := func(name, typ string) []libdns.RR {
		recs, err := p.GetRecords(ctx, zone)
		if err != nil {
			t.Fatalf("GetRecords: %v", err)
		}
		var out []libdns.RR
		for _, r := range recs {
			if rr := r.RR(); rr.Name == name && rr.Type == typ {
				out = append(out, rr)
			}
		}
		return out
	}

	// CNAME: create, then replace the target.
	if _, err := p.SetRecords(ctx, zone, []libdns.Record{libdns.CNAME{Name: cname, Target: "a.example.net."}}); err != nil {
		t.Fatalf("SetRecords (CNAME create): %v", err)
	}
	if _, err := p.SetRecords(ctx, zone, []libdns.Record{libdns.CNAME{Name: cname, Target: "b.example.net."}}); err != nil {
		t.Fatalf("SetRecords (CNAME replace): %v", err)
	}
	if got := find(cname, "CNAME"); len(got) != 1 || got[0].Data != "b.example.net." {
		t.Fatalf("CNAME after replace = %+v, want one record pointing to b.example.net.", got)
	}

	// MX: create, then change only the priority.
	if _, err := p.SetRecords(ctx, zone, []libdns.Record{libdns.MX{Name: mx, Preference: 10, Target: "mx.example.net."}}); err != nil {
		t.Fatalf("SetRecords (MX create): %v", err)
	}
	if _, err := p.SetRecords(ctx, zone, []libdns.Record{libdns.MX{Name: mx, Preference: 20, Target: "mx.example.net."}}); err != nil {
		t.Fatalf("SetRecords (MX priority): %v", err)
	}
	if got := find(mx, "MX"); len(got) != 1 || got[0].Data != "20 mx.example.net." {
		t.Fatalf("MX after priority change = %+v, want one record \"20 mx.example.net.\"", got)
	}
}
