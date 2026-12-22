package ctl

import (
	"bytes"
	"encoding/xml"
	"unicode/utf16"
)

func xmlText(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// TaskXML describes a hidden Windows scheduled task that runs a program whenever user logs on.
// A logon task of the current user can be created without administrator rights, and the program
// runs in that user's session, where VMware Workstation keeps the virtual machines. Priority 5 is
// normal; without it the task and everything it starts would run below normal.
func TaskXML(user, command, arguments, dir string) string {
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>` + xmlText(user) + `</UserId></LogonTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>` + xmlText(user) + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Hidden>true</Hidden>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author"><Exec><Command>` + xmlText(command) + `</Command><Arguments>` + xmlText(arguments) + `</Arguments><WorkingDirectory>` + xmlText(dir) + `</WorkingDirectory></Exec></Actions>
</Task>
`
}

// UTF16LE encodes text with a byte order mark, the encoding schtasks reads for task files.
func UTF16LE(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2+2*len(units))
	out = append(out, 0xFF, 0xFE)
	for _, u := range units {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}
