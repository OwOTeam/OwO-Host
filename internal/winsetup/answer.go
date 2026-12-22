package winsetup

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strings"
	"text/template"
	"unicode"
	"unicode/utf8"
)

// reservedUsers are accounts Windows has already, or names it refuses.
var reservedUsers = []string{"administrator", "guest", "defaultaccount", "wdagutilityaccount", "system", "network service", "local service", "none",
	"con", "prn", "aux", "nul"}

// ValidUser reports whether Windows accepts name for a local account.
func ValidUser(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 20 || strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") ||
		slices.Contains(reservedUsers, strings.ToLower(name)) {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return !unicode.IsPrint(r) || strings.ContainsRune(`"/\[]:;|=,+*?<>@%`, r)
	})
}

// Answer writes the answer file. It holds no password: the account starts without one, and Windows
// does not let such an account sign in over the network.
func Answer(m Media, e Edition, user string) ([]byte, error) {
	var out bytes.Buffer
	err := answerFile.Execute(&out, map[string]any{
		"Language": m.Language, "Index": e.Index, "User": user,
	})
	return out.Bytes(), err
}

// The first command stops Setup when a disk already holds Windows: booting the CD again later must
// not erase it. It then waits for ever, so Setup cannot go on should the shutdown fail. The second
// one skips the TPM check, and only that one. The empty product key keeps Setup from asking for one;
// the image index alone chooses the edition.
var answerFile = template.Must(template.New("autounattend").Funcs(template.FuncMap{"x": func(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}}).Parse(`<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
  <settings pass="windowsPE">
    <component name="Microsoft-Windows-International-Core-WinPE" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <SetupUILanguage>
        <UILanguage>{{x .Language}}</UILanguage>
      </SetupUILanguage>
      <InputLocale>{{x .Language}}</InputLocale>
      <SystemLocale>{{x .Language}}</SystemLocale>
      <UILanguage>{{x .Language}}</UILanguage>
      <UserLocale>{{x .Language}}</UserLocale>
    </component>
    <component name="Microsoft-Windows-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <RunSynchronous>
        <RunSynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Path>cmd.exe /c "for %i in (C D E F G H I J) do @if exist %i:\Windows\System32\config\SYSTEM (wpeutil shutdown &amp; ping -t 127.0.0.1)"</Path>
        </RunSynchronousCommand>
        <RunSynchronousCommand wcm:action="add">
          <Order>2</Order>
          <Path>reg.exe add HKLM\SYSTEM\Setup\LabConfig /v BypassTPMCheck /t REG_DWORD /d 1 /f</Path>
        </RunSynchronousCommand>
      </RunSynchronous>
      <DiskConfiguration>
        <WillShowUI>OnError</WillShowUI>
        <Disk wcm:action="add">
          <DiskID>0</DiskID>
          <WillWipeDisk>true</WillWipeDisk>
          <CreatePartitions>
            <CreatePartition wcm:action="add">
              <Order>1</Order>
              <Type>EFI</Type>
              <Size>300</Size>
            </CreatePartition>
            <CreatePartition wcm:action="add">
              <Order>2</Order>
              <Type>MSR</Type>
              <Size>16</Size>
            </CreatePartition>
            <CreatePartition wcm:action="add">
              <Order>3</Order>
              <Type>Primary</Type>
              <Extend>true</Extend>
            </CreatePartition>
          </CreatePartitions>
          <ModifyPartitions>
            <ModifyPartition wcm:action="add">
              <Order>1</Order>
              <PartitionID>1</PartitionID>
              <Format>FAT32</Format>
              <Label>System</Label>
            </ModifyPartition>
            <ModifyPartition wcm:action="add">
              <Order>2</Order>
              <PartitionID>3</PartitionID>
              <Format>NTFS</Format>
              <Label>Windows</Label>
              <Letter>C</Letter>
            </ModifyPartition>
          </ModifyPartitions>
        </Disk>
      </DiskConfiguration>
      <ImageInstall>
        <OSImage>
          <InstallFrom>
            <MetaData wcm:action="add">
              <Key>/IMAGE/INDEX</Key>
              <Value>{{.Index}}</Value>
            </MetaData>
          </InstallFrom>
          <InstallTo>
            <DiskID>0</DiskID>
            <PartitionID>3</PartitionID>
          </InstallTo>
        </OSImage>
      </ImageInstall>
      <UserData>
        <AcceptEula>true</AcceptEula>
        <ProductKey>
          <Key></Key>
          <WillShowUI>Never</WillShowUI>
        </ProductKey>
      </UserData>
    </component>
  </settings>
  <settings pass="oobeSystem">
    <component name="Microsoft-Windows-International-Core" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <InputLocale>{{x .Language}}</InputLocale>
      <SystemLocale>{{x .Language}}</SystemLocale>
      <UILanguage>{{x .Language}}</UILanguage>
      <UserLocale>{{x .Language}}</UserLocale>
    </component>
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <OOBE>
        <HideEULAPage>true</HideEULAPage>
        <HideOEMRegistrationScreen>true</HideOEMRegistrationScreen>
        <HideOnlineAccountScreens>true</HideOnlineAccountScreens>
        <HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE>
        <ProtectYourPC>1</ProtectYourPC>
      </OOBE>
      <UserAccounts>
        <LocalAccounts>
          <LocalAccount wcm:action="add">
            <Name>{{x .User}}</Name>
            <DisplayName>{{x .User}}</DisplayName>
            <Group>Administrators</Group>
            <Password>
              <Value></Value>
              <PlainText>true</PlainText>
            </Password>
          </LocalAccount>
        </LocalAccounts>
      </UserAccounts>
    </component>
  </settings>
</unattend>
`))
