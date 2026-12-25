package httpapi

import (
	"net/http"

	"owohost/internal/access"
	"owohost/internal/auth"
)

// need is what a route asks of the signed-in account. A zero need is any signed-in account.
type need struct {
	section access.Section
	level   access.Level
}

var (
	anyone    = need{}
	superOnly = need{level: access.Manage + 1} // no group grants more than Manage
)

// permissions classifies every API route. A route that matches no pattern here needs a super
// user, so a route added later stays closed until someone decides who may use it.
var permissions = map[string]need{
	"GET /api/v1/session":  anyone,
	"POST /api/v1/login":   anyone, // signing in as someone else from a signed-in browser
	"POST /api/v1/logout":  anyone,
	"POST /api/v1/elevate": anyone,
	"GET /api/v1/title":    anyone,
	"GET /api/v1/guide":    anyone, // each account its own
	"PUT /api/v1/guide":    anyone,
	"GET /api/v1/overview": anyone, // likewise
	// Its sync routes are left out: only administrators exist on several hosts under one name.
	"PUT /api/v1/overview/layout":  anyone,
	"PUT /api/v1/overview/devices": anyone,
	"PUT /api/v1/overview/look":    anyone,
	"GET /api/v1/settings":         anyone,
	"GET /api/v1/admin":            anyone, // lists only the pages the account may open
	"GET /api/v1/cli":              anyone,
	"GET /api/v1/components":       anyone, // decides which pages the navigation shows

	"GET /api/v1/host":                  {access.Monitor, access.View},
	"GET /api/v1/host/":                 {access.Monitor, access.View},
	"GET /api/v1/devices":               {access.Monitor, access.View},
	"GET /api/v1/devices/":              {access.Monitor, access.View},
	"GET /api/v1/hardware":              {access.Monitor, access.View},
	"GET /api/v1/cockpit":               {access.Monitor, access.View},
	"GET /api/v1/alerts":                {access.Monitor, access.View},
	"GET /api/v1/rgb":                   {access.Monitor, access.View},
	"PUT /api/v1/rgb/{id}":              {access.Host, access.Manage},
	"GET /api/v1/admin/usb":             {access.Monitor, access.View},
	"POST /api/v1/admin/usb/":           {access.Monitor, access.Operate},
	"GET /api/v1/admin/disks":           {access.Monitor, access.View},
	"GET /api/v1/admin/events":          {access.Monitor, access.View},
	"GET /api/v1/admin/services":        {access.Monitor, access.View},
	"GET /api/v1/admin/services/":       {access.Monitor, access.View},
	"POST /api/v1/admin/services/":      {access.Monitor, access.Operate},
	"GET /api/v1/inventory":             {access.VMs, access.View},
	"GET /api/v1/vms/":                  {access.VMs, access.View},
	"GET /api/v1/operations":            {access.VMs, access.View},
	"GET /api/v1/manage":                {access.VMs, access.View},
	"GET /api/v1/images":                {access.VMs, access.View},
	"GET /api/v1/networks":              {access.VMs, access.View},
	"GET /api/v1/places":                {access.VMs, access.View},
	"POST /api/v1/vms/{id}/power":       {access.VMs, access.Operate},
	"GET /api/v1/vms/{id}/console":      {access.VMs, access.Operate},
	"GET /api/v1/vms/{id}/console/ws":   {access.VMs, access.Operate},
	"PUT /api/v1/vms/{id}/console/size": {access.VMs, access.Operate},
	"PUT /api/v1/vms/{id}/note":         {access.VMs, access.Operate},
	"PUT /api/v1/vms/{id}/group":        {access.VMs, access.Operate},
	"/api/v1/vms":                       {access.VMs, access.Manage},
	"/api/v1/vms/":                      {access.VMs, access.Manage},
	"/api/v1/images/":                   {access.VMs, access.Manage},
	"/api/v1/networks/":                 {access.VMs, access.Manage},
	"/api/v1/places":                    {access.VMs, access.Manage},
	"/api/v1/groups":                    {access.VMs, access.Operate}, // categories only sort the list
	"/api/v1/groups/":                   {access.VMs, access.Operate},
	"GET /api/v1/schedules":             {access.VMs, access.View},
	"/api/v1/schedules":                 {access.VMs, access.Manage},
	"/api/v1/schedules/":                {access.VMs, access.Manage},
	"GET /api/v1/forwards":              {access.Host, access.View},
	"GET /api/v1/wireguard/endpoints":   {access.Host, access.View},
	"GET /api/v1/ddns":                  {access.Host, access.View},
	"GET /api/v1/ddns/":                 {access.Host, access.View},
	"GET /api/v1/admin/":                {access.Host, access.View},
	"/api/v1/forwards":                  {access.Host, access.Manage},
	"/api/v1/forwards/":                 {access.Host, access.Manage},
	"/api/v1/ddns/":                     {access.Host, access.Manage},
	"/api/v1/admin/":                    {access.Host, access.Manage},
	"GET /api/v1/update":                {access.System, access.View},
	"GET /api/v1/settings/":             {access.System, access.View},
	"GET /api/v1/alerts/":               {access.System, access.View},
	"/api/v1/update/":                   {access.System, access.Manage},
	"/api/v1/settings/":                 {access.System, access.Manage},
	"/api/v1/alerts/":                   {access.System, access.Manage},
	"PUT /api/v1/title":                 {access.System, access.Manage},
	"GET /api/v1/buzzer":                {access.System, access.View},
	"GET /api/v1/peers":                 {access.System, access.View},
	"GET /api/v1/admin/backups":         {access.System, access.View},
	"POST /api/v1/backups/delete":       {access.System, access.Manage},
	"/api/v1/peers":                     {access.System, access.Manage},
	"/api/v1/peers/":                    {access.System, access.Manage},
	"/api/v1/buzzer":                    {access.System, access.Manage},
	"/api/v1/buzzer/":                   {access.System, access.Manage},
}

// classifier finds the most specific pattern of permissions for a request, with the rules of
// http.ServeMux.
var classifier = func() *http.ServeMux {
	mux := http.NewServeMux()
	for pattern := range permissions {
		mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
	}
	return mux
}()

// needOf is what the request asks of the account.
func needOf(r *http.Request) need {
	_, pattern := classifier.Handler(r)
	if n, ok := permissions[pattern]; ok {
		return n
	}
	return superOnly
}

// allowed says whether the account may make the request under policy.
func allowed(a auth.Account, p access.Policy, r *http.Request) bool {
	n := needOf(r)
	if n == superOnly {
		return a.Super
	}
	return n.level == access.None || p.Level(a, n.section) >= n.level
}

// adminFeatureSection says which section each host access page belongs to.
func adminFeatureSection(feature string) access.Section {
	switch feature {
	case "usb", "disks", "events", "services":
		return access.Monitor
	case "backups":
		return access.System
	}
	return access.Host
}
