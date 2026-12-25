package boost

import (
	"math"
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func TestOptimizedMinutesPerToken(t *testing.T) {
	cases := []struct {
		name            string
		minutesPerToken int
		want            float64
	}{
		{"timer 10 min", 10, 5.0},
		{"timer 5 min", 5, 1.0 / (0.1 + 0.2)},
		{"timer unset", 0, 10.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &Contract{MinutesPerToken: tc.minutesPerToken}
			got := optimizedMinutesPerToken(c)
			if math.Abs(got-tc.want) > 1e-6 {
				t.Errorf("optimizedMinutesPerToken(%d) = %f, want %f", tc.minutesPerToken, got, tc.want)
			}
		})
	}
}

func TestOptimizedDeflectorTier(t *testing.T) {
	makeBooster := func(qual string) *Booster {
		return &Booster{
			ArtifactSet: ArtifactSet{
				Artifacts: []ei.Artifact{{Type: "Deflector", Quality: qual}},
			},
		}
	}

	if got, want := optimizedDeflectorTier(makeBooster("T4L")), optimizedDeflectorTier(makeBooster("T4E")); got != want {
		t.Errorf("T4L (%d) and T4E (%d) should have equal deflector tier", got, want)
	}
	if got, want := optimizedDeflectorTier(makeBooster("T3R")), optimizedDeflectorTier(makeBooster("T4C")); got != want {
		t.Errorf("T3R (%d) and T4C (%d) should have equal deflector tier", got, want)
	}
	if optimizedDeflectorTier(makeBooster("T4R")) <= optimizedDeflectorTier(makeBooster("T4C")) {
		t.Errorf("T4R should outrank T4C")
	}
	if optimizedDeflectorTier(&Booster{}) != 5 {
		t.Errorf("booster without saved delivery artifacts should default to T4C tier (5)")
	}
}

func TestOptimizedBoosterDeliveryRate_Fallback(t *testing.T) {
	empty := &Booster{UserID: "u1"}
	got := optimizedBoosterDeliveryRate(empty)
	if got <= 0 {
		t.Fatalf("expected positive fallback delivery rate, got %f", got)
	}

	saved := &Booster{
		UserID: "u2",
		ArtifactSet: ArtifactSet{
			Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4L"}},
			LayRate:   15.0,
			ShipRate:  12.5,
		},
	}
	if r := optimizedBoosterDeliveryRate(saved); math.Abs(r-12.5) > 1e-6 {
		t.Errorf("expected min(15.0, 12.5) = 12.5, got %f", r)
	}
}

func TestChooseOptimalTokens_Skips3AndMonotonic(t *testing.T) {
	b := &Booster{UserID: "u1", TECount: 100, IHRRate: DefaultLeggyIHR}
	rate := 10.0
	mpt := 5.0

	prev := 0
	// As suffixRate decreases (moving later in the boost order), optimal tokens should never decrease.
	for _, mult := range []float64{8, 6, 4, 2, 1} {
		tok := chooseOptimalTokens(b, rate, rate*mult, mpt)
		if tok == 3 {
			t.Errorf("chooseOptimalTokens returned 3 for suffix mult %v; 3 tokens should never be picked", mult)
		}
		if tok < prev {
			t.Errorf("optimal tokens decreased from %d to %d as position moved later (mult=%v)", prev, tok, mult)
		}
		prev = tok
	}
}

func TestReorderBoostersOptimized_AssignsTokensAndSorts(t *testing.T) {
	contract := &Contract{
		BoostOrder:      ContractOrderOptimized,
		State:           ContractStateSignup,
		MinutesPerToken: 10,
		Order:           []string{"low", "high", "helper"},
		Boosters: map[string]*Booster{
			"low": {
				UserID:  "low",
				TECount: 20,
				IHRRate: DefaultLeggyIHR,
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T3C"}},
					LayRate:   6.0,
					ShipRate:  6.0,
				},
			},
			"high": {
				UserID:  "high",
				TECount: 20,
				IHRRate: DefaultLeggyIHR,
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4L"}},
					LayRate:   16.0,
					ShipRate:  16.0,
				},
			},
			"helper": {
				UserID:   "helper",
				IsHelper: true,
				TECount:  100,
				IHRRate:  DefaultLeggyIHR,
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4L"}},
					LayRate:   20.0,
					ShipRate:  20.0,
				},
			},
		},
	}

	reorderBoosters(contract)

	if len(contract.Order) != 3 {
		t.Fatalf("expected 3 boosters in order, got %d", len(contract.Order))
	}
	if contract.Order[0] != "high" || contract.Order[1] != "low" || contract.Order[2] != "helper" {
		t.Errorf("unexpected order: %v (want [high low helper])", contract.Order)
	}
	for id, b := range contract.Boosters {
		if b.TokensWanted == 3 {
			t.Errorf("booster %s was assigned 3 tokens", id)
		}
		if b.TokensWanted < 0 || b.TokensWanted > 8 {
			t.Errorf("booster %s assigned out-of-range tokens: %d", id, b.TokensWanted)
		}
	}

	firstSortRate := getSortRate(contract, contract.Boosters["high"], false, nil)
	lastSortRate := getSortRate(contract, contract.Boosters["helper"], false, nil)
	if strings.Contains(firstSortRate, "+t") {
		t.Errorf("first booster should not have +t suffix: %q", firstSortRate)
	}
	if !strings.Contains(lastSortRate, "+t") {
		t.Errorf("last booster should have +t suffix: %q", lastSortRate)
	}
}

func TestGetBoostOrderString_WonkyLink(t *testing.T) {
	c := &Contract{
		BoostOrder: ContractOrderOptimized,
		State:      ContractStateSignup,
	}
	got := getBoostOrderString(c)
	if got != wonkyOptimizedOrderLink {
		t.Errorf("signup getBoostOrderString() = %q, want %q", got, wonkyOptimizedOrderLink)
	}
}

func TestBuildWonkyOptimizedTableData_AndPreview(t *testing.T) {
	contract := &Contract{
		ContractID:      "test-contract",
		CoopID:          "test-coop",
		ContractHash:    "hash123",
		BoostOrder:      ContractOrderOptimized,
		State:           ContractStateSignup,
		MinutesPerToken: 10,
		Order:           []string{"u1", "u2"},
		Boosters: map[string]*Booster{
			"u1": {
				UserID:       "u1",
				Nick:         "Alice",
				TECount:      100,
				IHRRate:      DefaultLeggyIHR,
				TokensWanted: 4,
				FuzzyOffset:  DefaultLeggyIHR * 0.02,
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4E"}},
					LayRate:   12.0,
					ShipRate:  12.0,
				},
			},
			"u2": {
				UserID:       "u2",
				Nick:         "Bob",
				TECount:      50,
				IHRRate:      DefaultLeggyIHR,
				TokensWanted: 5,
			},
		},
	}

	cols, rows, usedFallback := buildWonkyOptimizedTableData(contract)
	if len(cols) != 9 {
		t.Fatalf("expected 9 columns, got %d", len(cols))
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if !usedFallback {
		t.Errorf("expected usedFallback=true because Bob has no saved artifacts")
	}
	if rows[0].Cells[5].Text != "3.00/t" {
		t.Errorf("Alice Rate/Tok = %q, want 3.00/t", rows[0].Cells[5].Text)
	}
	if rows[0].Cells[6].Text != "T4E (7)" {
		t.Errorf("Alice Defl = %q, want T4E (7)", rows[0].Cells[6].Text)
	}
	if !strings.HasSuffix(rows[1].Cells[3].Text, "*") {
		t.Errorf("Bob Deliv should end with * for fallback, got %q", rows[1].Cells[3].Text)
	}
	if rows[1].Cells[4].Text != "5+" {
		t.Errorf("last booster Tok = %q, want 5+", rows[1].Cells[4].Text)
	}

	msg, err := BuildBoostOrderPreviewMessage(contract)
	if err != nil {
		t.Fatalf("BuildBoostOrderPreviewMessage returned error: %v", err)
	}
	if len(msg.Files) != 1 || msg.Files[0].Name != "boost_order.png" {
		t.Errorf("expected boost_order.png attachment, got %d files", len(msg.Files))
	}
}
