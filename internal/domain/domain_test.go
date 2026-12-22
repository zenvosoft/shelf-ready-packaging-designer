package domain

import (
	"math"
	"strings"
	"testing"

	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/audit"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/fault"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/store"
)

var (
	tin   = Product{SKU: "TIN", Width: 80, Depth: 60, Height: 100, Weight: 500, Layers: 2, Turn: true}
	board = Board{Code: "B", Thickness: 3, Grammage: 400, ECT: 5, Recycled: 70, Cost: 0.5}
	cfg   = Settings{Clearance: 4, Headroom: 2, Flap: 35, Offcut: 0, TearLoss: 20}
)

func rules(limits map[string]float64) RuleSet {
	return RuleSet{Retailer: "R", Limits: limits, PalletL: 1200, PalletW: 800, PalletH: 150, LoadH: 1200, LoadKg: 1000}
}

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.006*math.Max(1, math.Abs(want)) {
		t.Errorf("%s: got %g, want %g", name, got, want)
	}
}

func TestCalculate(t *testing.T) {
	d := Design{Style: CaseTear, Facings: 4, Deep: 3, Layers: 1, Lip: 26, Wall: 60, Sales: 6, Shops: 100}
	r := Calculate(cfg, tin, board, rules(map[string]float64{"shelf_depth": 400}), d)
	near(t, "width", r.Width, 330)   // 4 x 80 + 4 + 6
	near(t, "depth", r.Depth, 190)   // 3 x 60 + 4 + 6
	near(t, "height", r.Height, 114) // 100 + 2 + 12
	near(t, "shelf", r.ShelfHeight, 106)
	near(t, "visible", r.Visible, 80) // 26 - 6 = 20 of 100 mm covered
	near(t, "area", r.Area, 0.32680)  // (1040 + 35) x (114 + 190)
	near(t, "board", r.BoardG, 130.72)
	near(t, "gross", r.Gross, 6.1307)
	near(t, "days", r.Days, 14)
	near(t, "strength", r.Strength, 5.87*5*math.Sqrt(1040*3)*0.8)
	if r.Units != 12 || r.ShelfDeep != 2 || r.PalletLayers != 9 {
		t.Errorf("%+v", r)
	}
	near(t, "load", r.Load, 8*6.1307*9.81)
	near(t, "weekly packs", r.WeeklyPacks, 50)
	// Turned, the depth of 60 mm faces the shopper.
	d.Turned = true
	near(t, "turned", Calculate(cfg, tin, board, rules(nil), d).Width, 250)
	// A tray: (330 + 120) x (190 + 60 + 26).
	d.Turned, d.Style = false, TrayFilm
	r = Calculate(cfg, tin, board, rules(nil), d)
	near(t, "tray", r.Area, 0.1242)
	if r.Strength != 0 || r.Stack() != 0 {
		t.Error("a film pack has no strength of its own", r.Stack())
	}
	// Nothing breaks with a pack that is larger than the pallet.
	d.Facings = 100
	if r = Calculate(cfg, tin, board, rules(nil), d); r.PalletPacks != 0 || r.Fill != 0 {
		t.Errorf("%+v", r)
	}
}

func TestPattern(t *testing.T) {
	for _, c := range []struct {
		a, b float64
		want int
	}{{400, 300, 8}, {600, 400, 4}, {500, 300, 6}, {1300, 100, 0}, {1200, 800, 1}} {
		got := pattern(1200, 800, c.a, c.b)
		if len(got) != c.want {
			t.Errorf("%g x %g: %d packs, want %d", c.a, c.b, len(got), c.want)
		}
		for i, r := range got {
			if r.X < 0 || r.Y < 0 || r.X+r.W > 1200 || r.Y+r.H > 800 {
				t.Errorf("%+v hangs over", r)
			}
			for _, o := range got[:i] {
				if r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H {
					t.Errorf("%+v and %+v overlap", r, o)
				}
			}
		}
	}
}

func TestJudgeAndSuggest(t *testing.T) {
	rs := rules(map[string]float64{"max_width": 300, "min_visible": 85, "max_days": 10, "min_recycled": 70, "no_plastic": 1, "max_colours": 2})
	rs.Wishes = []string{"max_colours"}
	rs.Questions = []string{"Opens without a knife?"}
	rs.Trials = []string{TrialOpening}
	d := Design{Style: CaseTear, Facings: 4, Deep: 3, Layers: 1, Lip: 26, Wall: 60, Colours: 4}
	state := map[string]string{}
	help := map[string]string{}
	for _, f := range Judge(cfg, tin, board, rs, d, Calculate(cfg, tin, board, rs, d), nil) {
		state[f.Key], help[f.Key] = f.State, f.Advice
	}
	want := map[string]string{"max_width": Fail, "min_visible": Fail, "max_days": Open, "min_recycled": Pass, "no_plastic": Pass, "max_colours": Fail, "question": Open, "trial": Open}
	for k, v := range want {
		if state[k] != v {
			t.Errorf("%s: got %s, want %s", k, state[k], v)
		}
	}
	if help["max_width"] != "At most 3 side by side fit." || !strings.Contains(help["min_visible"], "to 21 mm") {
		t.Error(help)
	}
	s := Suggest(cfg, tin, board, rs, Design{Style: CaseTear, Lip: 20, Wall: 60, Sales: 14}, false)
	if s.Tried != 20*20*2*2 || len(s.Options) == 0 {
		t.Fatal(s.Tried, len(s.Options))
	}
	for i, o := range s.Options {
		if o.Width > 300 || o.Units > 20 || i > 0 && o.BoardPerUnit < s.Options[i-1].BoardPerUnit {
			t.Errorf("%+v", o.Design)
		}
	}
	if s = Suggest(cfg, tin, board, rs, Design{Style: CaseTear, Lip: 60, Wall: 60, Sales: 14}, false); len(s.Options) != 0 || s.Blocked[0].Label != "Visible front of the product at least" {
		t.Error("a front edge of 60 mm hides too much", s.Blocked)
	}
}

func TestApproval(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(db, audit.New(db))
	if err := db.Load(); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err error, want string) {
		t.Helper()
		if f, ok := fault.As(err); !ok || !strings.Contains(f.Message, want) {
			t.Fatalf("want %q, got %v", want, err)
		}
	}
	must(s.SaveProduct("t", 0, tin))
	must(s.SaveBoard("t", 0, board))
	rs := rules(map[string]float64{"max_width": 400})
	rs.Trials = []string{TrialShelf}
	_, err = s.SaveRuleSet("t", 0, rs)
	must(err)
	in := Design{Name: "A", ProductID: 1, BoardID: 1, RuleSetID: 1, Style: CaseTear, Facings: 4, Deep: 3, Layers: 1, Lip: 20, Wall: 60}
	bad := in
	bad.Layers = 3
	_, err = s.SaveDesign("t", 0, bad)
	refused(err, "2 layer")
	bad = in
	bad.Wall = 10
	_, err = s.SaveDesign("t", 0, bad)
	refused(err, "at least as high")
	_, err = s.SaveDesign("t", 0, in)
	must(err)
	refused(s.Decide("t", 1, true, ""), "not waiting")
	must(s.Submit("t", 1))
	refused(s.Decide("t", 1, true, ""), "Trial")
	must(s.AddTrial("t", Trial{DesignID: 1, Kind: TrialShelf, Date: Today(), Packs: 5, Passed: true}))
	must(s.Decide("t", 1, true, ""))
	_, err = s.SaveDesign("t", 1, in)
	refused(err, "new version")
	// The retailer lowers the width: the approved design no longer fits.
	rs.Limits = map[string]float64{"max_width": 300}
	_, err = s.SaveRuleSet("t", 1, rs)
	must(err)
	o, err := s.Overview()
	must(err)
	if len(o.Outdated) != 1 {
		t.Fatalf("%+v", o)
	}
	id, err := s.Copy("t", 1, 0)
	must(err)
	_, err = s.Copy("t", 1, 0)
	refused(err, "exists already")
	in.Facings = 3
	_, err = s.SaveDesign("t", id, in)
	must(err)
	must(s.Submit("t", id))
	must(s.Decide("t", id, true, "Trial waived by the buyer"))
	v, err := s.DesignByID(1)
	must(err)
	if v.Status != Replaced || len(v.Versions) != 1 {
		t.Fatalf("%+v", v.Design)
	}
}
