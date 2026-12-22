// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"math"
	"sort"

	"zenvosoft.com/shelf-ready-packaging-designer/internal/domain"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/auth"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/fault"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/web"
)

type server struct {
	svc *domain.Service
}

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.dashboard)
	app.Page("GET /configure", auth.Viewer, s.configure)

	app.Page("GET /designs", auth.Viewer, s.designList)
	app.Page("GET /designs/export.csv", auth.Viewer, s.designExport)
	app.Page("GET /designs/new", auth.Operator, s.designNew)
	app.Page("POST /designs/new", auth.Operator, s.designCreate)
	app.Page("GET /designs/{id}", auth.Viewer, s.designView)
	app.Page("GET /designs/{id}/sheet", auth.Viewer, s.designSheet)
	app.Page("GET /designs/{id}/edit", auth.Operator, s.designEdit)
	app.Page("POST /designs/{id}/edit", auth.Operator, s.designUpdate)
	app.Page("POST /designs/{id}/answers", auth.Operator, act(s.designAnswers))
	app.Page("POST /designs/{id}/submit", auth.Operator, act(s.designSubmit))
	app.Page("POST /designs/{id}/decide", auth.Supervisor, act(s.designDecide))
	app.Page("POST /designs/{id}/copy", auth.Operator, s.designCopy)
	app.Page("POST /designs/{id}/trials", auth.Operator, act(s.trialAdd))

	app.Page("GET /report", auth.Viewer, s.report)
	app.Page("GET /report/export.csv", auth.Viewer, s.reportExport)

	app.Page("GET /rules", auth.Viewer, s.ruleList)
	app.Page("GET /rules/new", auth.Supervisor, s.ruleNew)
	app.Page("POST /rules/new", auth.Supervisor, s.ruleSave)
	app.Page("GET /rules/{id}", auth.Viewer, s.ruleView)
	app.Page("GET /rules/{id}/edit", auth.Supervisor, s.ruleEdit)
	app.Page("POST /rules/{id}/edit", auth.Supervisor, s.ruleSave)

	app.Page("GET /products", auth.Viewer, s.productList)
	app.Page("GET /products/new", auth.Operator, s.productNew)
	app.Page("POST /products/new", auth.Operator, s.productSave)
	app.Page("GET /products/{id}/edit", auth.Operator, s.productEdit)
	app.Page("POST /products/{id}/edit", auth.Operator, s.productSave)
	app.Page("GET /boards", auth.Viewer, s.boardList)
	app.Page("GET /boards/new", auth.Supervisor, s.boardNew)
	app.Page("POST /boards/new", auth.Supervisor, s.boardSave)
	app.Page("GET /boards/{id}/edit", auth.Supervisor, s.boardEdit)
	app.Page("POST /boards/{id}/edit", auth.Supervisor, s.boardSave)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/designs", auth.Viewer, s.apiDesigns)
	app.API("GET /api/v1/designs/{id}", auth.Viewer, s.apiDesign)
	app.API("GET /api/v1/rules", auth.Viewer, s.apiRules)
	app.API("POST /api/v1/evaluate", auth.Viewer, s.apiEvaluate)
}

func (s *server) dashboard(c *web.Ctx) error {
	d, err := s.svc.Overview()
	if err != nil {
		return err
	}
	return c.Render("dashboard", "Dashboard", d)
}

type listPage struct {
	F      *web.Form
	Rows   any
	Pager  web.Pager
	Opt    map[string][]web.Option
	Export string
}

type reportPage struct {
	Rows     []domain.DesignRow
	Kg       float64
	Cost     float64
	Bars     []web.Point
	Currency string
}

// reportData collects the approved designs, the largest use of board first.
func (s *server) reportData() (d reportPage, err error) {
	if d.Rows, err = s.svc.Designs(domain.DesignFilter{State: domain.Approved}); err != nil {
		return d, err
	}
	cfg, err := s.svc.Settings()
	d.Currency = cfg.Currency
	sort.SliceStable(d.Rows, func(a, b int) bool { return d.Rows[a].R.YearlyBoardKg > d.Rows[b].R.YearlyBoardKg })
	for _, r := range d.Rows {
		d.Kg += r.R.YearlyBoardKg
		d.Cost += r.R.WeeklyPacks * 52 * r.R.Cost
		if len(d.Bars) < 12 {
			d.Bars = append(d.Bars, web.Point{Label: r.Name, Value: r.R.BoardPerUnit, Text: tenth(r.R.BoardPerUnit) + " g"})
		}
	}
	return d, err
}

func (s *server) report(c *web.Ctx) error {
	d, err := s.reportData()
	if err != nil {
		return err
	}
	return c.Render("report", "Material report", d)
}

func (s *server) reportExport(c *web.Ctx) error {
	d, err := s.reportData()
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(d.Rows))
	for _, r := range d.Rows {
		out = append(out, []string{r.Name, r.Product.SKU, r.Rules.Label(), r.Board.Code, whole(r.R.Units), tenth(r.R.BoardG), tenth(r.R.BoardPerUnit), money(r.R.CostPerUnit), tenth(r.R.Fill), whole(r.R.PalletUnits), tenth(r.R.WeeklyPacks), tenth(r.R.YearlyBoardKg)})
	}
	return c.CSV("packaging-material.csv", []string{"design", "sku", "retailer", "board", "units", "board_g_per_pack", "board_g_per_unit", "board_cost_per_unit", "pallet_area_percent", "units_per_pallet", "packs_per_week", "board_kg_per_year"}, out)
}

func (s *server) settingsForm(c *web.Ctx) error {
	v, err := s.svc.Settings()
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{
		"clearance": web.FormatFloat(v.Clearance), "headroom": web.FormatFloat(v.Headroom), "flap": web.FormatFloat(v.Flap), "offcut": web.FormatFloat(v.Offcut),
		"tear_loss": web.FormatFloat(v.TearLoss), "currency": v.Currency,
	})
	return c.Render("settings", "Assumptions", editPage{F: f, Title: "Assumptions"})
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	in := domain.Settings{
		Clearance: f.Float("clearance", "Clearance", 0, 100, false), Headroom: f.Float("headroom", "Headroom", 0, 100, false), Flap: f.Float("flap", "Glue flap", 0, 200, false),
		Offcut: f.Float("offcut", "Offcut", 0, 80, false), TearLoss: f.Float("tear_loss", "Loss", 0, 90, false), Currency: f.Text("currency", "Currency", 8, true),
	}
	return submit(c, "settings", editPage{F: f, Title: "Assumptions"}, func() (string, string, error) {
		return "/settings", "Saved. All designs are calculated with the new values.", s.svc.SaveSettings(c.Actor(), in)
	})
}

type apiFinding struct {
	Rule     string `json:"rule"`
	Label    string `json:"label"`
	Limit    string `json:"limit"`
	Actual   string `json:"actual"`
	State    string `json:"state"`
	Required bool   `json:"required"`
	Advice   string `json:"advice,omitempty"`
}

type apiDesign struct {
	ID          int64        `json:"id,omitempty"`
	Name        string       `json:"name,omitempty"`
	Version     int64        `json:"version,omitempty"`
	Status      string       `json:"status,omitempty"`
	SKU         string       `json:"sku"`
	Rules       string       `json:"rules"`
	Board       string       `json:"board"`
	Style       string       `json:"style"`
	Facings     int64        `json:"facings"`
	Deep        int64        `json:"deep"`
	Layers      int64        `json:"layers"`
	Turned      bool         `json:"turned"`
	Units       int64        `json:"units"`
	Width       float64      `json:"width_mm"`
	Depth       float64      `json:"depth_mm"`
	Height      float64      `json:"height_mm"`
	ShelfHeight float64      `json:"shelf_height_mm"`
	Gross       float64      `json:"gross_kg"`
	Visible     float64      `json:"visible_percent"`
	BoardG      float64      `json:"board_g"`
	Stack       *float64     `json:"strength_factor"` // null when nothing loads the pack
	PalletPacks int64        `json:"packs_per_pallet"`
	PalletUnits int64        `json:"units_per_pallet"`
	Ready       bool         `json:"ready"`
	Broken      int          `json:"rules_broken"`
	Open        int          `json:"points_open"`
	Findings    []apiFinding `json:"findings,omitempty"`
}

func round(v float64, digits int) float64 {
	p := math.Pow10(digits)
	return math.Round(v*p) / p
}

func designJSON(d domain.DesignRow, findings bool) apiDesign {
	out := apiDesign{
		ID: d.ID, Name: d.Name, Version: d.Version, Status: d.Status, SKU: d.Product.SKU, Rules: d.Rules.Label(), Board: d.Board.Code, Style: d.Style, Facings: d.Facings, Deep: d.Deep, Layers: d.Layers, Turned: d.Turned,
		Units: d.R.Units, Width: round(d.R.Width, 1), Depth: round(d.R.Depth, 1), Height: round(d.R.Height, 1), ShelfHeight: round(d.R.ShelfHeight, 1), Gross: round(d.R.Gross, 3), Visible: round(d.R.Visible, 1), BoardG: round(d.R.BoardG, 1),
		PalletPacks: d.R.PalletPacks, PalletUnits: d.R.PalletUnits, Ready: d.Ready(), Broken: d.Fails, Open: d.Waiting,
	}
	if v := d.R.Stack(); !math.IsInf(v, 0) {
		v = round(v, 2)
		out.Stack = &v
	}
	if findings {
		for _, f := range d.Findings {
			out.Findings = append(out.Findings, apiFinding{f.Key, f.Label, f.Limit, f.Actual, f.State, !f.Wish, f.Advice})
		}
	}
	return out
}

func (s *server) apiDesigns(c *web.Ctx) error {
	rows, err := s.svc.Designs(filter(c))
	if err != nil {
		return err
	}
	rows, pager := web.Paginate(c, rows, 200)
	out := make([]apiDesign, 0, len(rows))
	for _, d := range rows {
		out = append(out, designJSON(d, false))
	}
	return c.JSON(200, map[string]any{"designs": out, "page": pager.Page, "pages": pager.Pages, "total": pager.Total})
}

func (s *server) apiDesign(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.DesignByID(id)
	if err != nil {
		return err
	}
	return c.JSON(200, designJSON(v.DesignRow, true))
}

type apiRuleSet struct {
	ID        int64              `json:"id"`
	Retailer  string             `json:"retailer"`
	Group     string             `json:"group"`
	Source    string             `json:"source"`
	Revision  int64              `json:"revision"`
	Limits    map[string]float64 `json:"limits"`
	Wishes    []string           `json:"recommended"`
	Questions []string           `json:"questions"`
	Trials    []string           `json:"trials"`
}

func (s *server) apiRules(c *web.Ctx) error {
	rows, err := s.svc.RuleSets(c.Query("q"), true)
	if err != nil {
		return err
	}
	out := make([]apiRuleSet, 0, len(rows))
	for _, r := range rows {
		out = append(out, apiRuleSet{r.ID, r.Retailer, r.Group, r.Source, r.Revision, r.Limits, r.Wishes, r.Questions, r.Trials})
	}
	return c.JSON(200, map[string]any{"rules": out})
}

// apiEvaluate calculates a pack without storing it.
func (s *server) apiEvaluate(c *web.Ctx) error {
	var in struct {
		SKU      string  `json:"sku"`
		Board    string  `json:"board"`
		Rules    int64   `json:"rules"`
		Style    string  `json:"style"`
		Facings  int64   `json:"facings"`
		Deep     int64   `json:"deep"`
		Layers   int64   `json:"layers"`
		Turned   bool    `json:"turned"`
		Lip      float64 `json:"front_edge_mm"`
		Wall     float64 `json:"side_mm"`
		Steps    int64   `json:"steps"`
		Colours  int64   `json:"colours"`
		Barcodes int64   `json:"barcodes"`
		Plastic  bool    `json:"plastic"`
		Sales    float64 `json:"units_per_shop_week"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if in.Sales < 0 || in.Sales > 1e6 {
		return fault.Invalid("units_per_shop_week", "units_per_shop_week is out of range.")
	}
	d := domain.Design{
		RuleSetID: in.Rules, Style: in.Style, Facings: in.Facings, Deep: in.Deep, Layers: in.Layers, Turned: in.Turned, Lip: in.Lip, Wall: in.Wall, Steps: in.Steps, Colours: in.Colours,
		Barcodes: in.Barcodes, Plastic: in.Plastic, Sales: in.Sales,
	}
	products, err := s.svc.Products("", true)
	if err != nil {
		return err
	}
	for _, p := range products {
		if p.SKU == in.SKU {
			d.ProductID = p.ID
		}
	}
	boards, err := s.svc.Boards(true)
	if err != nil {
		return err
	}
	for _, b := range boards {
		if b.Code == in.Board {
			d.BoardID = b.ID
		}
	}
	r, err := s.svc.Try(d)
	if err != nil {
		return err
	}
	return c.JSON(200, designJSON(r, true))
}
