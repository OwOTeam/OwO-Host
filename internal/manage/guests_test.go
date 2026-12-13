package manage

import "testing"

func TestGuessGuest(t *testing.T) {
	for _, tc := range []struct{ file, label, guest, family string }{
		{"Win11_24H2_Chinese_Simplified_x64.iso", "CCCOMA_X64FRE_ZH-CN_DV9", "windows11-64", "windows"},
		{"zh-cn_windows_10_consumer_editions_version_22h2.iso", "CCCOMA_X64FRE_ZH-CN_DV9", "windows9-64", "windows"},
		{"26100.1742.240906-0331.ge_release_svc_refresh_SERVER_EVAL_x64FRE_en-us.iso", "SSS_X64FREE_EN-US_DV9", "", "windows"},
		{"windows_server_2022.iso", "SSS_X64FRE_EN-US_DV9", "windows2019srvNext-64", "windows"},
		{"debian-13.0.0-amd64-netinst.iso", "Debian 13.0.0 amd64 n", "debian13-64", "linux"},
		{"ubuntu-24.04.1-live-server-amd64.iso", "Ubuntu-Server 24.04.1 LTS amd64", "ubuntu-64", "linux"},
		{"Rocky-9.4-x86_64-dvd.iso", "Rocky-9-4-x86_64-dvd", "rockyLinux-64", "linux"},
		{"FreeBSD-14.1-RELEASE-amd64-disc1.iso", "14_1_RELEASE_AMD64_CD", "freeBSD14-64", "bsd"},
		{"tools.iso", "", "", ""},
	} {
		guest, family := GuessGuest(tc.file, tc.label)
		if guest != tc.guest || family != tc.family {
			t.Errorf("%s / %s: got %q %q, want %q %q", tc.file, tc.label, guest, family, tc.guest, tc.family)
		}
	}
}

func TestGuestTableIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range GuestTable {
		if seen[g.ID] || g.Name == "" || (g.Firmware != "efi" && g.Firmware != "bios") {
			t.Errorf("bad entry %+v", g)
		}
		seen[g.ID] = true
	}
	for _, rule := range guessRules {
		if !seen[rule.guest] {
			t.Errorf("rule points at %q, which the wizard does not offer", rule.guest)
		}
	}
}
