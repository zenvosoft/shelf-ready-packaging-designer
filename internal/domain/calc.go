package domain

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// Rect is a rectangle of a drawing, in millimetres.
type Rect struct{ X, Y, W, H float64 }

// Result is the calculation of a design.
type Result struct {
	FaceW, FaceD  float64 // product as it stands in the pack
	Width         float64 // closed pack, outside
	Depth         float64
	Height        float64
	ShelfHeight   float64 // opened on the shelf
	Bottom        float64 // thickness below the products
	Units         int64
	Visible       float64 // percent of the front of the lowest product
	Area          float64 // m2 of board in the pack
	BoardG        float64 // g of board in the pack
	Gross         float64 // kg
	Cost          float64 // board bought for one pack
	Days          float64 // a pack lasts in one shop; 0 = no sales entered
	Layer         []Rect  // packs in one layer of the pallet
	Fill          float64 // percent of the pallet area
	PalletLayers  int64
	Strength      float64 // N, compression strength of an upright pack; 0 = not calculated
	Load          float64 // N on the lowest pack
	Bears         bool    // the products carry the stack
	ShelfDeep     int64   // packs one behind the other on the shelf
	WeeklyPacks   float64
	PalletPacks   int64
	PalletUnits   int64
	PalletKg      float64
	PalletH       float64
	BoardPerUnit  float64 // g
	CostPerUnit   float64
	YearlyBoardKg float64
}

// Stack is the strength divided by the load. It is infinite when nothing
// stands on the pack or when the products carry the load.
func (r Result) Stack() float64 {
	if r.Load == 0 || r.Bears {
		return math.Inf(1)
	}
	return r.Strength / r.Load
}

// Calculate works out the size, the material and the pallet of a design.
func Calculate(cfg Settings, p Product, b Board, rs RuleSet, d Design) Result {
	r := Result{FaceW: p.Width, FaceD: p.Depth, Bears: p.Bears}
	if d.Turned {
		r.FaceW, r.FaceD = p.Depth, p.Width
	}
	t := b.Thickness
	inH := float64(d.Layers)*p.Height + cfg.Headroom
	r.Width = float64(d.Facings)*r.FaceW + cfg.Clearance + 2*t
	r.Depth = float64(d.Deep)*r.FaceD + cfg.Clearance + 2*t
	perimeter, short := 2*(r.Width+r.Depth), min(r.Width, r.Depth)
	area := 0.0 // mm2
	switch d.Style {
	case CaseTear:
		// Slotted case: two flaps lie on each other at the bottom and at the top.
		r.Bottom, r.Height = 2*t, inH+4*t
		area = (perimeter + cfg.Flap) * (r.Height + short)
	case TrayHood:
		// The hood stands inside the height of the tray and closes with half flaps.
		r.Bottom, r.Height = t, inH+3*t
		area = tray(r, d) + (perimeter+cfg.Flap)*(r.Height+short/2)
	default:
		r.Bottom, r.Height = t, float64(d.Layers)*p.Height+t
		area = tray(r, d)
	}
	r.ShelfHeight = max(r.Bottom+float64(d.Layers)*p.Height, d.Wall)
	r.Units = d.Facings * d.Deep * d.Layers
	if p.Height > 0 {
		r.Visible = 100 * (1 - min(1, max(0, d.Lip-r.Bottom)/p.Height))
	}
	r.Area = area / 1e6
	r.BoardG = r.Area * b.Grammage
	r.Gross = (float64(r.Units)*p.Weight + r.BoardG) / 1000
	if cfg.Offcut < 100 {
		r.Cost = r.Area / (1 - cfg.Offcut/100) * b.Cost
	}
	if r.Units > 0 {
		r.BoardPerUnit, r.CostPerUnit = r.BoardG/float64(r.Units), r.Cost/float64(r.Units)
		r.WeeklyPacks = d.Sales * float64(d.Shops) / float64(r.Units)
		r.YearlyBoardKg = r.WeeklyPacks * 52 * r.BoardG / 1000
	}
	if d.Sales > 0 {
		r.Days = float64(r.Units) / d.Sales * 7
	}
	if depth := rs.Limits["shelf_depth"]; depth > 0 && r.Depth > 0 {
		r.ShelfDeep = int64(depth / r.Depth)
	}

	r.Layer = pattern(rs.PalletL, rs.PalletW, r.Width, r.Depth)
	n := int64(len(r.Layer))
	if n > 0 {
		r.Fill = 100 * float64(n) * r.Width * r.Depth / (rs.PalletL * rs.PalletW)
		r.PalletLayers = int64((rs.LoadH - rs.PalletH) / r.Height)
		if rs.LoadKg > 0 {
			r.PalletLayers = min(r.PalletLayers, int64(rs.LoadKg/(r.Gross*float64(n))))
		}
	}
	r.PalletPacks = n * r.PalletLayers
	r.PalletUnits = r.PalletPacks * r.Units
	r.PalletKg = float64(r.PalletPacks) * r.Gross
	r.PalletH = rs.PalletH + float64(r.PalletLayers)*r.Height
	r.Load = float64(max(0, r.PalletLayers-1)) * r.Gross * 9.81
	if d.Style != TrayFilm {
		// McKee, simplified: 5.87 x ECT x square root of (perimeter x thickness).
		r.Strength = 5.87 * b.ECT * math.Sqrt(perimeter*t)
		if d.Style == CaseTear {
			r.Strength *= 1 - cfg.TearLoss/100
		}
	}
	return r
}

// tray is the blank of a tray: the bottom, two sides and the back with the
// height of the wall, and the front with the height of the lip.
func tray(r Result, d Design) float64 {
	return (r.Width + 2*d.Wall) * (r.Depth + d.Wall + d.Lip)
}

// pattern places packs on a pallet without overhang. It tries every split of
// the pallet into two blocks, one with the packs along and one across.
func pattern(length, width, a, b float64) []Rect {
	if a <= 0 || b <= 0 || length <= 0 || width <= 0 {
		return nil
	}
	best := []Rect{}
	try := func(l, w float64, flip bool) {
		for _, s := range [][2]float64{{a, b}, {b, a}} {
			for i := 0; float64(i)*s[0] <= l; i++ {
				x := float64(i) * s[0]
				n := i*int(w/s[1]) + int((l-x)/s[1])*int(w/s[0])
				if n <= len(best) {
					continue
				}
				out := block(0, i, int(w/s[1]), s[0], s[1])
				out = append(out, block(x, int((l-x)/s[1]), int(w/s[0]), s[1], s[0])...)
				if flip {
					for k, r := range out {
						out[k] = Rect{r.Y, r.X, r.H, r.W}
					}
				}
				best = out
			}
		}
	}
	try(length, width, false)
	try(width, length, true)
	return best
}

func block(x float64, across, down int, w, h float64) (out []Rect) {
	for i := range across {
		for j := range down {
			out = append(out, Rect{x + float64(i)*w, float64(j) * h, w, h})
		}
	}
	return out
}

// States of a finding.
const (
	Pass = "ok"
	Fail = "fail"
	Open = "open" // still to be answered or tested
)

// Finding is the result of one rule.
type Finding struct {
	Key    string
	Label  string
	Limit  string
	Actual string
	State  string
	Wish   bool   // only recommended
	Advice string // how to meet the rule
}

// Blocks reports whether the finding stands against an approval.
func (f Finding) Blocks() bool { return !f.Wish && f.State != Pass }

func text(v float64, unit string) string {
	if math.IsInf(v, 1) {
		return "no load"
	}
	s := fmt.Sprintf("%g", math.Round(v*10)/10)
	if unit != "" {
		s += " " + unit
	}
	return s
}

// value returns what the design has for a rule.
func value(key string, b Board, d Design, r Result) float64 {
	switch key {
	case "min_width", "max_width":
		return r.Width
	case "max_depth", "shelf_depth":
		return r.Depth
	case "max_height":
		return r.Height
	case "max_shelf_height":
		return r.ShelfHeight
	case "max_weight":
		return r.Gross
	case "min_facings":
		return float64(d.Facings)
	case "min_units", "max_units":
		return float64(r.Units)
	case "min_days", "max_days":
		return r.Days
	case "max_lip":
		return d.Lip
	case "min_visible":
		return r.Visible
	case "min_fill":
		return r.Fill
	case "min_stack":
		return r.Stack()
	case "min_recycled":
		return b.Recycled
	case "no_plastic":
		if d.Plastic || d.Style == TrayFilm {
			return 0
		}
		return 1
	case "max_steps":
		return float64(d.Steps)
	case "max_colours":
		return float64(d.Colours)
	case "min_barcodes":
		return float64(d.Barcodes)
	}
	return 0
}

// check compares one rule with the design.
func check(def RuleDef, limit float64, b Board, d Design, r Result) (state string, actual float64) {
	actual = value(def.Key, b, d, r)
	if (def.Key == "min_days" || def.Key == "max_days") && d.Sales <= 0 {
		return Open, actual
	}
	// Millimetres and percent are compared as they are shown, with one decimal.
	have := actual
	if !math.IsInf(have, 1) {
		have = math.Round(have*10) / 10
	}
	if def.Min && have >= limit || !def.Min && have <= limit {
		return Pass, actual
	}
	return Fail, actual
}

// Judge checks a design against every rule of a retailer. trials holds the
// result of the last trial of each kind.
func Judge(cfg Settings, p Product, b Board, rs RuleSet, d Design, r Result, trials map[string]bool) (out []Finding) {
	for _, l := range rs.Lines() {
		state, actual := check(l.RuleDef, l.Limit, b, d, r)
		f := Finding{Key: l.Key, Label: l.Label, Limit: text(l.Limit, l.Unit), Actual: text(actual, l.Unit), State: state, Wish: l.Wish}
		if l.Key == "no_plastic" {
			f.Limit, f.Actual = "none", map[bool]string{true: "none", false: "has plastic"}[actual == 1]
		}
		if l.Key == "min_stack" && r.Bears {
			f.Actual = "carried by the products"
		}
		switch state {
		case Open:
			f.Actual, f.Advice = "", "Enter how many units a shop sells in a week."
		case Fail:
			f.Advice = advice(l.Key, l.Limit, cfg, p, b, d, r)
		}
		out = append(out, f)
	}
	if len(r.Layer) == 0 || r.PalletLayers < 1 {
		out = append(out, Finding{Key: "pallet", Label: "Fits on the pallet", Limit: "at least one pack", Actual: "none", State: Fail, Advice: "Make the pack smaller or lighter, or check the pallet of the rules."})
	}
	for _, q := range rs.Questions {
		yes, answered := d.Answers[q]
		f := Finding{Key: "question", Label: q, Limit: "yes", State: Open, Advice: "Answer this in the design."}
		if answered {
			f.Actual, f.State, f.Advice = "yes", Pass, ""
			if !yes {
				f.Actual, f.State = "no", Fail
			}
		}
		out = append(out, f)
	}
	for _, k := range rs.Trials {
		f := Finding{Key: "trial", Label: "Trial: " + TrialNames[k], Limit: "passed", State: Open, Advice: "Record the trial."}
		if passed, done := trials[k]; done {
			f.Actual, f.State, f.Advice = "passed", Pass, ""
			if !passed {
				f.Actual, f.State, f.Advice = "failed", Fail, "Change the design in a new version, or repeat the trial."
			}
		}
		out = append(out, f)
	}
	return out
}

// advice turns a limit back into something the designer can change.
func advice(key string, limit float64, cfg Settings, p Product, b Board, d Design, r Result) string {
	t := b.Thickness
	fit := func(room, size float64, name string) string {
		if n := int(room / size); n >= 1 && size > 0 {
			return fmt.Sprintf("At most %d %s fit.", n, name)
		}
		return "Not even one product fits. Turn it, or choose a thinner board."
	}
	switch key {
	case "max_width":
		return fit(limit-2*t-cfg.Clearance, r.FaceW, "side by side")
	case "min_width":
		return fmt.Sprintf("Use %d or more side by side.", int(math.Ceil((limit-2*t-cfg.Clearance)/r.FaceW)))
	case "max_depth", "shelf_depth":
		return fit(limit-2*t-cfg.Clearance, r.FaceD, "one behind the other")
	case "max_height":
		return fit(limit-(r.Height-float64(d.Layers)*p.Height), p.Height, "layers")
	case "max_shelf_height":
		return fit(limit-r.Bottom, p.Height, "layers")
	case "max_weight":
		if n := int((limit*1000 - r.BoardG) / p.Weight); n >= 1 {
			return fmt.Sprintf("At most about %d products.", n)
		}
		return "The product is too heavy for this limit."
	case "min_facings":
		return "Put more products side by side."
	case "min_units":
		return "Add a row or a layer."
	case "max_units":
		return "Take away a row or a layer."
	case "min_days":
		return fmt.Sprintf("Use %d or more products.", int(math.Ceil(limit*d.Sales/7)))
	case "max_days":
		return fmt.Sprintf("Use at most %d products.", int(limit*d.Sales/7))
	case "max_lip":
		return "Lower the front edge."
	case "min_visible":
		return fmt.Sprintf("Lower the front edge to %d mm or less.", int(r.Bottom+p.Height*(1-limit/100)))
	case "min_fill":
		return "Choose another arrangement. The configurator compares them."
	case "min_stack":
		if r.Strength == 0 {
			return "A tray with film carries no load by itself. Choose another style, or products that carry the stack."
		}
		return fmt.Sprintf("Use a board with an edge crush of %.1f kN/m or more, or fewer layers on the pallet.", b.ECT*limit/r.Stack())
	case "min_recycled":
		return "Choose a board with more recycled fibre."
	case "no_plastic":
		return "Leave out film, windows, tape and handles made of plastic."
	case "max_steps":
		return "Simplify the opening."
	case "max_colours":
		return "Print fewer colours."
	case "min_barcodes":
		return "Print the barcode on more sides."
	}
	return ""
}

// Option is an arrangement the configurator offers.
type Option struct {
	Design
	Result
	Wishes int // recommendations that are not met
}

// Suggestion is the answer of the configurator.
type Suggestion struct {
	Tried   int
	Options []Option
	Blocked []Blocker
}

// Blocker is a rule that ruled out arrangements.
type Blocker struct {
	Label string
	Count int
}

const (
	maxAcross = 20
	maxLayers = 6
	maxShown  = 20
)

// Suggest tries every arrangement up to 20 x 20 in 6 layers against the rules
// that follow from the arrangement, and sorts what is left by board per unit or
// by units on a pallet.
func Suggest(cfg Settings, p Product, b Board, rs RuleSet, base Design, byPallet bool) (s Suggestion) {
	blocked := map[string]int{}
	turns := []bool{false}
	if p.Turn && p.Width != p.Depth {
		turns = append(turns, true)
	}
	for _, turned := range turns {
		for f := int64(1); f <= maxAcross; f++ {
			for deep := int64(1); deep <= maxAcross; deep++ {
				for l := int64(1); l <= min(max(p.Layers, 1), maxLayers); l++ {
					d := base
					d.Facings, d.Deep, d.Layers, d.Turned = f, deep, l, turned
					r := Calculate(cfg, p, b, rs, d)
					s.Tried++
					ok, wishes := true, 0
					for _, line := range rs.Lines() {
						if !line.Shape {
							continue
						}
						if state, _ := check(line.RuleDef, line.Limit, b, d, r); state == Fail {
							if line.Wish {
								wishes++
								continue
							}
							ok = false
							blocked[line.Label]++
						}
					}
					if r.PalletPacks < 1 {
						ok = false
						blocked["Fits on the pallet"]++
					}
					if ok {
						s.Options = append(s.Options, Option{d, r, wishes})
					}
				}
			}
		}
	}
	sort.SliceStable(s.Options, func(a, b int) bool {
		x, y := s.Options[a], s.Options[b]
		if x.Wishes != y.Wishes {
			return x.Wishes < y.Wishes
		}
		if byPallet && x.PalletUnits != y.PalletUnits {
			return x.PalletUnits > y.PalletUnits
		}
		return x.BoardPerUnit < y.BoardPerUnit
	})
	s.Options = slices.Clip(s.Options[:min(len(s.Options), maxShown)])
	for k, n := range blocked {
		s.Blocked = append(s.Blocked, Blocker{k, n})
	}
	sort.Slice(s.Blocked, func(a, b int) bool {
		if s.Blocked[a].Count != s.Blocked[b].Count {
			return s.Blocked[a].Count > s.Blocked[b].Count
		}
		return s.Blocked[a].Label < s.Blocked[b].Label
	})
	return s
}
