package service

import (
	"errors"
	"testing"
	"time"

	"arcticexpress/internal/domain"
)

// conflictFixture builds a source and a target voyage with one confirmed booking
// on the source, declares customs once so a confirmed baseline exists, then
// applies a port change so the source manifest version moves on. It returns the
// fixture and the version the broker still believes in.
func conflictFixture(t *testing.T) (*fixture, int) {
	t.Helper()
	f := newFixture()
	f.seedVoyage("V1", 4, testBase.Add(500*time.Hour), testBase.Add(2000*time.Hour), testBase.Add(2100*time.Hour))
	f.seedVoyage("V2", 4, testBase.Add(500*time.Hour), testBase.Add(2000*time.Hour), testBase.Add(2100*time.Hour))
	f.seedForwarder("F1", true)
	b := f.createAndConfirmBooking("V1", "F1", testBase)

	m, err := f.customs.PrepareManifest("V1")
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	declared, err := f.customs.DeclareCustoms("V1", m.Version)
	if err != nil {
		t.Fatalf("initial declare: %v", err)
	}
	staleVersion := declared.Version

	pc, err := f.route.RequestPortChange(b.ID, "V1", "V2", "suez_congestion")
	if err != nil {
		t.Fatalf("request port change: %v", err)
	}
	if _, err := f.route.ApplyPortChange(pc.ID); err != nil {
		t.Fatalf("apply port change: %v", err)
	}
	return f, staleVersion
}

// TestDeclareCustomsReportsVersionConflict covers a customs declaration filed
// against a manifest version that a parallel port change already moved past:
// the broker must be told the declaration failed, because the manifest is rolled
// back and loading is frozen behind it.
func TestDeclareCustomsReportsVersionConflict(t *testing.T) {
	f, staleVersion := conflictFixture(t)

	m, err := f.customs.DeclareCustoms("V1", staleVersion)
	if err == nil {
		t.Fatalf("declaring against a stale version must fail, got manifest %+v with nil error", m)
	}
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("errors.Is(err, domain.ErrConflict) = false for %#v; the version conflict must stay identifiable", err)
	}

	// The manifest and the voyage really are frozen behind that failure.
	if m == nil {
		t.Fatal("expected the rolled-back manifest to be returned alongside the error")
	}
	if m.Status != domain.ManifestFrozen {
		t.Fatalf("manifest status = %s, want frozen", m.Status)
	}
	if m.Version != staleVersion {
		t.Fatalf("manifest version = %d, want it rolled back to %d", m.Version, staleVersion)
	}
	v, err := f.route.Voyage("V1")
	if err != nil {
		t.Fatalf("voyage: %v", err)
	}
	if !v.ManifestFrozen {
		t.Fatal("voyage loading must be frozen after a declaration conflict")
	}
}

// TestDeclareCustomsAfterConflictKeepsReportingFrozen covers the follow-up: once
// frozen, further declarations keep failing until both roles reconfirm.
func TestDeclareCustomsAfterConflictKeepsReportingFrozen(t *testing.T) {
	f, staleVersion := conflictFixture(t)

	if _, err := f.customs.DeclareCustoms("V1", staleVersion); err == nil {
		t.Fatal("first stale declaration must fail")
	}

	m, err := f.customs.Manifest("V1")
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if _, err := f.customs.DeclareCustoms("V1", m.Version); err == nil {
		t.Fatal("declaring again while frozen must fail")
	}
	if _, err := f.customs.PrepareManifest("V1"); err == nil {
		t.Fatal("preparing again while the voyage is frozen must fail")
	}

	// Dual confirmation clears the freeze.
	if _, err := f.customs.ConfirmManifest("V1", domain.RoleRouteOps); err != nil {
		t.Fatalf("route ops confirm: %v", err)
	}
	final, err := f.customs.ConfirmManifest("V1", domain.RoleCustoms)
	if err != nil {
		t.Fatalf("customs confirm: %v", err)
	}
	if final.Status != domain.ManifestReconfirmed {
		t.Fatalf("manifest status = %s, want reconfirmed", final.Status)
	}
	v, _ := f.route.Voyage("V1")
	if v.ManifestFrozen {
		t.Fatal("voyage should be unfrozen after dual confirmation")
	}
}

// TestDeclareCustomsSucceedsOnCurrentVersion pins the happy path: a declaration
// filed against the current version locks the cutoff and reports success.
func TestDeclareCustomsSucceedsOnCurrentVersion(t *testing.T) {
	f := newFixture()
	cutoff := testBase.Add(2000 * time.Hour)
	f.seedVoyage("V1", 4, testBase.Add(500*time.Hour), cutoff, cutoff.Add(10*time.Hour))
	f.seedForwarder("F1", true)
	f.createAndConfirmBooking("V1", "F1", testBase)

	m, err := f.customs.PrepareManifest("V1")
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	declared, err := f.customs.DeclareCustoms("V1", m.Version)
	if err != nil {
		t.Fatalf("declare against the current version: %v", err)
	}
	if declared.Status != domain.ManifestConfirmed {
		t.Fatalf("manifest status = %s, want confirmed", declared.Status)
	}
	if !declared.Cutoff.Equal(cutoff) {
		t.Fatalf("cutoff = %s, want %s", declared.Cutoff.Format(time.RFC3339), cutoff.Format(time.RFC3339))
	}
	v, _ := f.route.Voyage("V1")
	if v.ManifestFrozen {
		t.Fatal("a successful declaration must not freeze the voyage")
	}
}

// TestDeclareCustomsOnUnknownVoyageIsNotFound pins the lookup failure mode.
func TestDeclareCustomsOnUnknownVoyageIsNotFound(t *testing.T) {
	f := newFixture()
	if _, err := f.customs.DeclareCustoms("V-nope", 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("declare on unknown voyage: err = %v, want ErrNotFound", err)
	}
}
