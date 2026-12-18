package manage

import (
	"regexp"
	"slices"
	"strings"
)

// Guest is an operating system the creation wizard offers. IDs are VMware's guestOS values, checked
// against Workstation 17.6; Name is the product name, which is not translated.
type Guest struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Family   string `json:"family"`        // "windows", "linux", "bsd" or "other"
	Firmware string `json:"firmware"`      // what new machines start with
	TPM      bool   `json:"tpm,omitempty"` // needs a virtual TPM, which only the Workstation window can add
}

var GuestTable = []Guest{
	{"windows11-64", "Windows 11", "windows", "efi", true},
	{"windows9-64", "Windows 10", "windows", "efi", false},
	{"windows2022srvNext-64", "Windows Server 2025", "windows", "efi", false},
	{"windows2019srvNext-64", "Windows Server 2022", "windows", "efi", false},
	{"windows2019srv-64", "Windows Server 2019", "windows", "efi", false},
	{"ubuntu-64", "Ubuntu", "linux", "efi", false},
	{"debian13-64", "Debian 13", "linux", "efi", false},
	{"debian12-64", "Debian 12", "linux", "efi", false},
	{"debian11-64", "Debian 11", "linux", "bios", false},
	{"rhel10-64", "Red Hat Enterprise Linux 10", "linux", "efi", false},
	{"rhel9-64", "Red Hat Enterprise Linux 9", "linux", "efi", false},
	{"rhel8-64", "Red Hat Enterprise Linux 8", "linux", "efi", false},
	{"rockyLinux-64", "Rocky Linux", "linux", "efi", false},
	{"almaLinux-64", "AlmaLinux", "linux", "efi", false},
	{"centos9-64", "CentOS Stream 9", "linux", "efi", false},
	{"oraclelinux9-64", "Oracle Linux 9", "linux", "efi", false},
	{"fedora-64", "Fedora", "linux", "efi", false},
	{"opensuse-64", "openSUSE", "linux", "efi", false},
	{"sles15-64", "SUSE Linux Enterprise 15", "linux", "efi", false},
	{"freeBSD14-64", "FreeBSD 14", "bsd", "bios", false},
	{"other6xlinux-64", "Other Linux (6.x kernel)", "linux", "bios", false},
	{"other5xlinux-64", "Other Linux (5.x kernel)", "linux", "bios", false},
	{"other-64", "Other 64-bit system", "other", "bios", false},
}

// Guests are the IDs of GuestTable, in its order.
var Guests = func() []string {
	ids := make([]string, len(GuestTable))
	for i, g := range GuestTable {
		ids[i] = g.ID
	}
	return ids
}()

// guessRules match an installer's file name or volume label, most specific first.
var guessRules = []struct {
	pattern *regexp.Regexp
	guest   string
}{
	{regexp.MustCompile(`(?i)win(dows)?[ _.-]*11`), "windows11-64"},
	{regexp.MustCompile(`(?i)win(dows)?[ _.-]*10`), "windows9-64"},
	{regexp.MustCompile(`(?i)server[ _.-]*2025`), "windows2022srvNext-64"},
	{regexp.MustCompile(`(?i)server[ _.-]*2022`), "windows2019srvNext-64"},
	{regexp.MustCompile(`(?i)server[ _.-]*2019`), "windows2019srv-64"},
	{regexp.MustCompile(`(?i)ubuntu`), "ubuntu-64"},
	{regexp.MustCompile(`(?i)debian[ _.-]*13`), "debian13-64"},
	{regexp.MustCompile(`(?i)debian[ _.-]*12`), "debian12-64"},
	{regexp.MustCompile(`(?i)debian[ _.-]*11`), "debian11-64"},
	{regexp.MustCompile(`(?i)rocky`), "rockyLinux-64"},
	{regexp.MustCompile(`(?i)alma`), "almaLinux-64"},
	{regexp.MustCompile(`(?i)rhel[ _.-]*10`), "rhel10-64"},
	{regexp.MustCompile(`(?i)rhel[ _.-]*9`), "rhel9-64"},
	{regexp.MustCompile(`(?i)rhel[ _.-]*8`), "rhel8-64"},
	{regexp.MustCompile(`(?i)centos[ _.-]*stream[ _.-]*9`), "centos9-64"},
	{regexp.MustCompile(`(?i)\bOL[ _.-]*9|oracle[ _.-]*linux[ _.-]*9`), "oraclelinux9-64"},
	{regexp.MustCompile(`(?i)fedora`), "fedora-64"},
	{regexp.MustCompile(`(?i)opensuse`), "opensuse-64"},
	{regexp.MustCompile(`(?i)\bSLE[ _.-]*15`), "sles15-64"},
	{regexp.MustCompile(`(?i)freebsd[ _.-]*14`), "freeBSD14-64"},
}

// windowsLabel is the volume label of Microsoft's own Windows installers, the same for several versions.
var windowsLabel = regexp.MustCompile(`(?i)^(CCCOMA|CCSA|CPBA|CENA|SSS|CTSA)_X64`)

// GuessGuest suggests a guestOS for an installer from its file name and volume label. A Windows
// label alone does not say which version, so family is "windows" and guest stays "" then.
func GuessGuest(fileName, label string) (guest, family string) {
	for _, text := range []string{label, strings.TrimSuffix(fileName, ".iso")} {
		for _, rule := range guessRules {
			if rule.pattern.MatchString(text) {
				i := slices.IndexFunc(GuestTable, func(g Guest) bool { return g.ID == rule.guest })
				return rule.guest, GuestTable[i].Family
			}
		}
	}
	if windowsLabel.MatchString(label) {
		return "", "windows"
	}
	return "", ""
}
