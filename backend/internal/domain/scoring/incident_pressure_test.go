// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only

package scoring

import (
	"math"
	"testing"
)

// #1665 — severity-graded incident pressure and the critical-incident floor.
// The numbered comments are the issue's acceptance criteria.

// floorBase is a measured tenant whose other three factors are all 0, so the
// incident factor is isolated: its contribution is exactly 0.15 × raw. Only the
// incident counts and the mitigation credit of `with` are used.
func floorBase(with TenantInput) TenantInput {
	return TenantInput{
		CriticalRisks: 0, HighRisks: 0, TotalRisks: 10, HasRiskData: true,
		ImplementedControls: 10, ApplicableControls: 10, HasComplianceData: true,
		HasVulnData:             true,
		OpenLowIncidents:        with.OpenLowIncidents,
		OpenMediumIncidents:     with.OpenMediumIncidents,
		OpenHighIncidents:       with.OpenHighIncidents,
		OpenCriticalIncidents:   with.OpenCriticalIncidents,
		HasIncidentData:         true,
		MitigationEffectiveness: with.MitigationEffectiveness,
	}
}

func factorOf(t *testing.T, r Result, key FactorKey) (Factor, bool) {
	t.Helper()
	for _, f := range r.Breakdown {
		if f.Key == key {
			return f, true
		}
	}
	return Factor{}, false
}

func requireIncident(t *testing.T, r Result, raw, contribution float64) {
	t.Helper()
	f, ok := factorOf(t, r, FactorIncidentPressure)
	if !ok {
		t.Fatal("incident_pressure missing from the breakdown")
	}
	if !f.Available {
		t.Fatal("incident_pressure should be available")
	}
	if math.Abs(f.Raw-raw) > 1e-9 || math.Abs(f.Contribution-contribution) > 1e-9 {
		t.Fatalf("incident raw/contribution = %v/%v, want %v/%v", f.Raw, f.Contribution, raw, contribution)
	}
}

func requireNoFloor(t *testing.T, r Result) {
	t.Helper()
	if _, ok := factorOf(t, r, FactorCriticalIncidentFloor); ok {
		t.Fatalf("no floor expected, breakdown %+v", r.Breakdown)
	}
	if _, ok := r.Inputs["critical_incident_floor"]; ok {
		t.Fatal("no floor expected in the inputs")
	}
}

// 1. No open incident: raw 0, contribution 0, no floor.
func TestIncidentPressure_NoOpenIncident(t *testing.T) {
	r := ComputeTenant(floorBase(TenantInput{}), at)
	assertResultSane(t, r)
	requireIncident(t, r, 0, 0)
	requireNoFloor(t, r)
	if r.Value != 0 || r.Band != BandLow {
		t.Errorf("value/band = %v/%q, want 0/low", r.Value, r.Band)
	}
}

// 2. One open high incident: raw 20, contribution 3.0, no floor.
func TestIncidentPressure_OneHigh_NoFloor(t *testing.T) {
	r := ComputeTenant(floorBase(TenantInput{OpenHighIncidents: 1}), at)
	assertResultSane(t, r)
	requireIncident(t, r, 20, 3.0)
	requireNoFloor(t, r)
	if r.Value != 3.0 || r.Band != BandLow {
		t.Errorf("value/band = %v/%q, want 3/low", r.Value, r.Band)
	}
}

// 3. One open critical incident on the base tenant: raw 50, contribution 7.5,
// value lifted to 25.0 (medium), the lift shown as its own line.
func TestIncidentPressure_OneCritical_FloorApplied(t *testing.T) {
	r := ComputeTenant(floorBase(TenantInput{OpenCriticalIncidents: 1}), at)
	assertResultSane(t, r)
	requireIncident(t, r, 50, 7.5)

	if r.Value != 25.0 || r.Band != BandMedium || r.BandLabelI18nKey != BandMedium.I18nKey() {
		t.Fatalf("value/band = %v/%q, want 25/medium", r.Value, r.Band)
	}
	if r.Inherent != 25.0 || r.InherentBand != BandMedium || r.Residual != 25.0 {
		t.Errorf("inherent/residual = %v/%v, want 25/25", r.Inherent, r.Residual)
	}
	floor, ok := factorOf(t, r, FactorCriticalIncidentFloor)
	if !ok {
		t.Fatal("the floor must be an explicit breakdown line")
	}
	if floor.Contribution != 17.5 || floor.Weight != 0 || floor.Raw != CriticalIncidentFloor || !floor.Available {
		t.Errorf("floor line = %+v, want contribution 17.5, weight 0, raw 25", floor)
	}
	if floor.LabelI18nKey != "score.factor.critical_incident_floor" {
		t.Errorf("floor label key = %q", floor.LabelI18nKey)
	}
	if r.Inputs["critical_incident_floor"] != CriticalIncidentFloor {
		t.Errorf("inputs must name the floor, got %v", r.Inputs["critical_incident_floor"])
	}
	if last := r.Breakdown[len(r.Breakdown)-1]; last.Key != FactorCriticalIncidentFloor {
		t.Errorf("the floor line comes after the factors, last is %q", last.Key)
	}
}

// 3 (residual). The mitigation credit cannot take the displayed value back
// below the floor; the inherent, already above it, is left alone.
func TestIncidentPressure_Floor_HoldsAgainstMitigation(t *testing.T) {
	in := TenantInput{
		CriticalRisks: 2, HighRisks: 2, TotalRisks: 10, HasRiskData: true,
		ImplementedControls: 5, ApplicableControls: 10, HasComplianceData: true,
		OpenCriticalIncidents: 1, HasIncidentData: true,
		MitigationEffectiveness: 0.8,
	}
	without := in
	without.OpenCriticalIncidents = 0
	unfloored := ComputeTenant(without, at)

	r := ComputeTenant(in, at)
	assertResultSane(t, r)
	if r.Inherent < CriticalIncidentFloor {
		t.Fatalf("fixture: inherent %v should already be above the floor", r.Inherent)
	}
	if r.Value != CriticalIncidentFloor || r.Band != BandMedium {
		t.Fatalf("value/band = %v/%q, want 25/medium", r.Value, r.Band)
	}
	floor, ok := factorOf(t, r, FactorCriticalIncidentFloor)
	if !ok || floor.Contribution != 0 {
		t.Errorf("floor line = %+v (present %v), want contribution 0 (the inherent was not lifted)", floor, ok)
	}
	if unfloored.Value >= CriticalIncidentFloor {
		t.Errorf("fixture: without the incident the value %v should be under the floor", unfloored.Value)
	}
}

// 4. A tenant already above the floor (40.0) is not lowered and gets no line.
func TestIncidentPressure_AboveFloor_Untouched(t *testing.T) {
	r := ComputeTenant(TenantInput{
		TotalRisks: 10, HasRiskData: true,
		ImplementedControls: 1, ApplicableControls: 10, HasComplianceData: true, // gap 90 → 22.5
		KEVVulnerabilities: 2, HasVulnData: true, // raw 40 → 8.0
		OpenCriticalIncidents: 1, HasIncidentData: true, // raw 50 → 7.5
	}, at)
	assertResultSane(t, r)
	// 22.5 + 8.0 + 7.5 = 38.0; the floor at 25 must not touch it.
	if r.Value != 38.0 || r.Band != BandMedium {
		t.Fatalf("value/band = %v/%q, want 38/medium", r.Value, r.Band)
	}
	requireNoFloor(t, r)

	r = ComputeTenant(TenantInput{
		TotalRisks: 10, HasRiskData: true,
		ImplementedControls: 1, ApplicableControls: 10, HasComplianceData: true, // 22.5
		KEVVulnerabilities: 2, CriticalVulnerabilities: 2, HasVulnData: true, // raw 50 → 10.0
		OpenCriticalIncidents: 1, HasIncidentData: true, // 7.5
	}, at)
	if r.Value != 40.0 {
		t.Fatalf("value = %v, want 40.0", r.Value)
	}
	requireNoFloor(t, r)
}

// 5. Saturation: raw clamps at 100, contribution 15.0, value within 100.
func TestIncidentPressure_Saturates(t *testing.T) {
	for name, in := range map[string]TenantInput{
		"two critical":         {OpenCriticalIncidents: 2},
		"many critical":        {OpenCriticalIncidents: 40},
		"mix above 100":        {OpenCriticalIncidents: 1, OpenHighIncidents: 3},
		"no critical, raw 106": {OpenHighIncidents: 5, OpenLowIncidents: 3},
	} {
		r := ComputeTenant(floorBase(in), at)
		assertResultSane(t, r)
		f, _ := factorOf(t, r, FactorIncidentPressure)
		if f.Raw != 100 || f.Contribution != 15.0 {
			t.Errorf("%s: raw/contribution = %v/%v, want 100/15", name, f.Raw, f.Contribution)
		}
		if r.Value > MaxScore {
			t.Errorf("%s: value %v exceeds 100", name, r.Value)
		}
	}
}

// 6. A medium incident keeps 2.2's 8 points; a low one is worth 2.
func TestIncidentPressure_MediumUnchanged_LowGraded(t *testing.T) {
	r := ComputeTenant(floorBase(TenantInput{OpenMediumIncidents: 1}), at)
	requireIncident(t, r, 8, 1.2)
	requireNoFloor(t, r)

	r = ComputeTenant(floorBase(TenantInput{OpenLowIncidents: 1}), at)
	requireIncident(t, r, 2, 0.3)
	requireNoFloor(t, r)

	// Negative counts (a corrupt source) are read as zero, never subtracted.
	r = ComputeTenant(floorBase(TenantInput{OpenLowIncidents: -5, OpenHighIncidents: 1}), at)
	requireIncident(t, r, 20, 3.0)
	if r.Inputs["open_incidents"] != 1 {
		t.Errorf("open_incidents = %v, want 1", r.Inputs["open_incidents"])
	}
}

// 7. No incident data, or a tenant that is not measured: no floor, and the
// factor is unavailable exactly as before.
func TestIncidentPressure_NoDataOrUnmeasured_NoFloor(t *testing.T) {
	noData := floorBase(TenantInput{OpenCriticalIncidents: 3})
	noData.HasIncidentData = false
	r := ComputeTenant(noData, at)
	assertResultSane(t, r)
	requireNoFloor(t, r)
	if f, _ := factorOf(t, r, FactorIncidentPressure); f.Available || f.Weight != 0 || f.Contribution != 0 {
		t.Errorf("incident factor without data = %+v, want unavailable with no weight", f)
	}
	if r.Value != 0 {
		t.Errorf("value = %v, want 0", r.Value)
	}

	unmeasured := ComputeTenant(TenantInput{OpenCriticalIncidents: 2, HasIncidentData: true}, at)
	if unmeasured.Measured || unmeasured.ReasonI18nKey != ReasonNoData {
		t.Fatalf("measured=%v reason=%q, want not measured", unmeasured.Measured, unmeasured.ReasonI18nKey)
	}
	requireNoFloor(t, unmeasured)
}

// The per-severity counts travel in the inputs, so the explainer can say what
// the factor was computed from.
func TestIncidentPressure_InputsExposeSeverityCounts(t *testing.T) {
	r := ComputeTenant(floorBase(TenantInput{
		OpenLowIncidents: 1, OpenMediumIncidents: 2, OpenHighIncidents: 3, OpenCriticalIncidents: 4,
	}), at)
	want := map[string]int{
		"open_low_incidents": 1, "open_medium_incidents": 2, "open_high_incidents": 3,
		"critical_open_incidents": 4, "open_incidents": 10,
	}
	for k, v := range want {
		if r.Inputs[k] != v {
			t.Errorf("inputs[%s] = %v, want %d", k, r.Inputs[k], v)
		}
	}
}
