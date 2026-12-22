// Command shelf-ready-packaging-designer calculates display packs and checks
// them against the rules of retailers.
package main

import (
	"log"

	"zenvosoft.com/shelf-ready-packaging-designer/internal/domain"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/handlers"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/auth"
	"zenvosoft.com/shelf-ready-packaging-designer/internal/platform/web"
	"zenvosoft.com/shelf-ready-packaging-designer/ui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app, err := web.New(web.Config{
		Name:      "Shelf-Ready Pack Designer",
		Tagline:   "Find the display pack that fits the shelf, the pallet and the rules of your retailer.",
		Accent:    "#0f766e",
		Port:      8125,
		RoleNames: map[string]string{auth.Operator: "Packaging designer", auth.Supervisor: "Packaging manager"},
		Nav: []web.NavItem{
			{Label: "Dashboard", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Configurator", Path: "/configure", Role: auth.Viewer},
			{Label: "Designs", Path: "/designs", Role: auth.Viewer},
			{Label: "Retailer rules", Path: "/rules", Role: auth.Viewer},
			{Label: "Products", Path: "/products", Role: auth.Viewer},
			{Label: "Boards", Path: "/boards", Role: auth.Viewer},
			{Label: "Material report", Path: "/report", Role: auth.Viewer},
			{Label: "Assumptions", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		return err
	}
	handlers.Register(app, domain.New(app.DB, app.Audit))
	return app.Run()
}
