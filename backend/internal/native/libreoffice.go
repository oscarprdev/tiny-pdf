package native

import (
	"net/url"
	"time"
)

// LibreOffice converts between office formats, HTML and PDF:
// "--convert-to", "pdf", "--outdir", "out", "in/a.docx". It often exits with 0
// without having converted anything, so look for the file in the result.
type LibreOffice struct{}

func (LibreOffice) Name() string { return "LibreOffice" }

// Paths starts with the program itself, as soffice is a shell script around it.
func (LibreOffice) Paths() []string {
	return []string{
		"/usr/lib/libreoffice/program/oosplash",
		"/opt/libreoffice/program/oosplash",
		"/usr/bin/soffice",
		"/Applications/LibreOffice.app/Contents/MacOS/soffice",
	}
}

func (LibreOffice) Setup(dir string) Setup {
	profile := url.URL{Scheme: "file", Path: dir + "/profile"}
	return Setup{
		Args: []string{
			"-env:UserInstallation=" + profile.String(), // nothing is kept from one run to the next
			"--headless", "--nologo", "--nodefault", "--norestore", "--nolockcheck", "--nofirststartwizard",
		},
		Env:         []string{"SAL_USE_VCLPLUGIN=svp"}, // draw in memory, there is no screen
		Files:       map[string][]byte{"profile/user/registrymodifications.xcu": []byte(libreOfficeProfile)},
		UnixSockets: true, // it doesn't start without the one that finds a LibreOffice already open
		Children:    true,
		Limits:      Limits{Time: 2 * time.Minute, Memory: 1 << 30, Processes: 200},
	}
}

// libreOfficeProfile turns off what a document could do besides being read:
// macros, active content, and links to other files and addresses. The sandbox
// does not depend on it. Never updating links is 2 in Writer and 1 in Calc.
const libreOfficeProfile = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>3</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="DisableMacrosExecution" oor:op="fuse"><value>true</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="DisableActiveContent" oor:op="fuse"><value>true</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="BlockUntrustedRefererLinks" oor:op="fuse"><value>true</value></prop></item>
<item oor:path="/org.openoffice.Office.Writer/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>2</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>1</value></prop></item>
</oor:items>
`
