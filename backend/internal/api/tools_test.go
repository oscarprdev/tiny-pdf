package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	url2 "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// program is a native.Tool of these tests: the test binary itself.
type program struct{}

func (program) Name() string { return "test program" }
func (program) Paths() []string {
	if runtime.GOOS == "linux" {
		return []string{"/proc/self/exe"}
	}
	return []string{os.Args[0]}
}
func (program) Setup(string) native.Setup { return native.Setup{Args: []string{"test-program"}} }

// testProgram is what it does when it is run: it copies its input, or says that
// it is running and hangs.
func testProgram(args []string) {
	if args[0] == "hang" {
		os.WriteFile("out/hanging", nil, 0o600)
		time.Sleep(time.Minute)
	}
	data, _ := os.ReadFile("in/a.pdf")
	os.WriteFile("out/a.pdf", data, 0o600)
}

// hanging is the folders of the hanging programs. The workers have no TMPDIR, so
// theirs are in /tmp.
func hanging() []string {
	found, _ := filepath.Glob("/tmp/tpdf-*/out/hanging")
	return found
}

// killWhileRunning asks s for a tool that hangs, and gives up once its program
// is running, which has the worker killed. It returns when the request is over.
func killWhileRunning(t *testing.T, s *Server, token, id string) {
	t.Helper()
	ctx, giveUp := context.WithCancel(t.Context())
	defer giveUp()
	r := httptest.NewRequestWithContext(ctx, "POST", "/api/pdfs/"+id+"/tools/test-heavy", strings.NewReader(`{"do": "hang"}`))
	r.Header.Set("Authorization", "Bearer "+token)
	w, over := httptest.NewRecorder(), make(chan struct{})
	go func() {
		defer close(over)
		s.ServeHTTP(w, r)
	}()
	for end := time.Now().Add(20 * time.Second); len(hanging()) == 0; time.Sleep(10 * time.Millisecond) {
		select {
		case <-over:
			t.Fatalf("it never ran: %d %s", w.Code, w.Body)
		default:
		}
		if time.Now().After(end) {
			t.Fatal("it never ran")
		}
	}
	giveUp()
	<-over
	// The guard is quick to clean up, but it does so on its own.
	for end := time.Now().Add(5 * time.Second); len(hanging()) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("left behind: %q", hanging())
		}
	}
}

// runner is a Runner that runs nothing.
type runner struct{ missing bool }

func (r runner) Available(native.Tool) error {
	if r.missing {
		return native.ErrNotAvailable
	}
	return nil
}

func (r runner) Run(_ context.Context, _ native.Tool, job native.Job) (native.Result, error) {
	return native.Result{Files: job.Files}, r.Available(nil)
}

type testOptions struct {
	Do       string `json:"do"`
	Password string `json:"password"`
	Picture  []byte `json:"picture"`
}

// testTool does what its options say.
func testTool(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	var opts testOptions
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	made := func(name string, data []byte) *ToolResult { return &ToolResult{Files: []NewFile{{name, data}}} }
	switch opts.Do {
	case "two":
		return &ToolResult{Files: []NewFile{{in.Base() + "-1", in.Data}, {in.Base() + "-2", in.Data}}, Info: map[string]int{"saved": 7}}, nil
	case "tell":
		return &ToolResult{Info: fmt.Sprintf("%s, %d pages, %d bytes attached", in.Name, in.Doc.PageCount(), len(opts.Picture))}, nil
	case "refuse":
		return nil, Refuse("Pick at least %d pages.", 2)
	case "fail":
		return nil, errors.New("broken with " + opts.Password)
	case "junk":
		return made("x", []byte("not a PDF")), nil
	case "wait":
		<-ctx.Done()
		return nil, ctx.Err()
	case "run", "hang":
		res, err := in.Runner.Run(ctx, program{}, native.Job{Args: []string{opts.Do}, Files: map[string][]byte{"a.pdf": in.Data}})
		if err != nil {
			return nil, err
		}
		return made(in.Base()+"-run", res.Files["a.pdf"]), nil
	}
	return made(in.Base()+"-new.pdf", in.Data), nil
}

func rawTool(_ context.Context, in *ToolInput) (*ToolResult, error) {
	var opts testOptions
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	return &ToolResult{Info: strings.TrimSpace(fmt.Sprintf("%s %t %d %s", in.Name, in.Doc == nil, len(in.Data), opts.Password))}, nil
}

var needs = []native.Tool{program{}}

var (
	_ = registerTool(Tool{ID: "test-silent", Run: testTool})
	_ = registerTool(Tool{ID: "test-heavy", Needs: needs, Run: testTool})
	_ = registerTool(Tool{ID: "test-odd", Access: 7, Run: testTool})
	_ = registerTool(Tool{ID: "convert/test", Needs: needs, Run: testTool})
	_ = registerTool(Tool{ID: "test-upload", Needs: needs, Upload: true, Run: rawTool})
	_ = registerTool(Tool{ID: "test-light", Access: Guests, Run: testTool})
	_ = registerTool(Tool{ID: "test-program", Access: Guests, Needs: needs, Run: testTool})
	_ = registerTool(Tool{ID: "test-raw", Access: Guests, Raw: true, Run: rawTool})
	_ = registerTool(Tool{ID: "test-strict", Run: testTool, Limits: ToolLimits{Time: 200 * time.Millisecond, Pages: 2, Files: 1}})
	_ = registerTool(Tool{ID: "test-small", Run: testTool, Limits: ToolLimits{Input: 100}})
)

func options(do string) map[string]string { return map[string]string{"do": do} }

type toolAnswer struct {
	Files []File
	Info  any
}

func (c client) tool(id, tool string, body any, want int) toolAnswer {
	c.t.Helper()
	var out toolAnswer
	json.Unmarshal(c.call("POST", "/api/pdfs/"+id+"/tools/"+tool, body, want), &out)
	return out
}

func TestAToolMakesNewFiles(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "ana-tools")
	id := uploaded(t, c)
	before := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK)

	out := c.tool(id, "test-light", options("two"), http.StatusCreated)
	if len(out.Files) != 2 || out.Files[0].Name != "a-1.pdf" || out.Files[1].Name != "a-2.pdf" || out.Files[0].ID <= out.Files[1].ID {
		t.Fatalf("files = %+v", out.Files)
	}
	if fmt.Sprint(out.Info) != "map[saved:7]" {
		t.Errorf("info = %v", out.Info)
	}
	for _, f := range out.Files {
		if got := kinds(c.history(f.ID)); got != "upload" {
			t.Errorf("history of %s = %s", f.ID, got)
		}
	}
	if got := c.tool(id, "test-light", map[string]any{"do": "tell", "picture": []byte("dots")}, http.StatusOK); fmt.Sprint(got.Info) != "a.pdf, 1 pages, 4 bytes attached" {
		t.Errorf("info = %v", got.Info)
	}
	if out := c.tool(id, "test-light", nil, http.StatusCreated); out.Files[0].Name != "a-new.pdf" {
		t.Errorf("without options: %+v", out.Files)
	}
	if after := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(before, after) || kinds(c.history(id)) != "upload" {
		t.Error("the original changed")
	}
}

func TestAToolThatFailsSaysLittleAndStoresNothing(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "ben-tools")
	id := uploaded(t, c)
	for do, want := range map[string]struct {
		status int
		msg    string
	}{
		"refuse": {http.StatusUnprocessableEntity, "Pick at least 2 pages."},
		"fail":   {http.StatusUnprocessableEntity, "couldn’t be processed"},
		"junk":   {http.StatusUnprocessableEntity, "couldn’t be processed"},
	} {
		body := string(c.call("POST", "/api/pdfs/"+id+"/tools/test-light", map[string]string{"do": do, "password": "hunter2"}, want.status))
		if !strings.Contains(body, want.msg) || strings.Contains(body, "hunter2") {
			t.Errorf("%s: %s", do, body)
		}
	}
	if body := c.call("POST", "/api/pdfs/"+id+"/tools/test-light", []byte(`{"passwort": "hunter2"}`), http.StatusBadRequest); bytes.Contains(body, []byte("hunter2")) {
		t.Errorf("quoted: %s", body)
	}
	c.tool("1-gone.pdf", "test-light", nil, http.StatusNotFound)
	c.tool("nope", "test-light", nil, http.StatusBadRequest)
	c.tool(id, "nope", nil, http.StatusNotFound)
	c.tool(id, "", nil, http.StatusMethodNotAllowed) // no tool is asked for
	c.tool(id, "convert/docx", nil, http.StatusNotFound)
	c.tool(id, "test-upload", nil, http.StatusNotImplemented)
	c.call("GET", "/api/pdfs/"+id+"/tools/test-light", nil, http.StatusMethodNotAllowed)
	var list []File
	json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 1 {
		t.Errorf("files = %+v", list)
	}
}

func TestToolLimits(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "eve-tools")
	id := uploaded(t, c)
	c.tool(id, "test-strict", options("wait"), http.StatusUnprocessableEntity)
	c.tool(id, "test-strict", options("two"), http.StatusRequestEntityTooLarge)
	c.tool(id, "test-small", nil, http.StatusRequestEntityTooLarge)
	var long File
	json.Unmarshal(c.call("POST", "/api/pdfs?name=long.pdf", pagesFixture(3), http.StatusCreated), &long)
	if body := c.call("POST", "/api/pdfs/"+long.ID+"/tools/test-strict", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "3 pages") {
		t.Errorf("too many pages: %s", body)
	}
	// Out of room, nothing of it is stored.
	tight := as(t, New(testStore(t), "", signIn(t)).WithQuota(int64(3*len(pdf.Sample(false)))), "tight-tools")
	id = uploaded(t, tight)
	tight.tool(id, "test-light", options("two"), http.StatusInsufficientStorage)
}

// A tool open to guests says so. Everything else is refused, however it is
// asked for, and before anything is run.
func TestGuestsOnlyUseWhatIsOpenToThem(t *testing.T) {
	srv := httptest.NewServer(New(testStore(t), "", signIn(t)).WithTools(runner{}, nil, nil))
	defer srv.Close()
	sandboxed := New(testStore(t), "", signIn(t))
	sandboxed.WithTools(runner{}, sandboxed.pdfWorker, inProcess{sandboxed}) // checked by the worker alone
	inner := httptest.NewServer(sandboxed)
	defer inner.Close()
	const id = "1-a.pdf"
	files := map[string][]byte{id: pdf.Sample(false)}

	for _, path := range []string{
		"/api/pdfs/" + id + "/tools/test-silent",
		"/api/pdfs/" + id + "/tools/test-heavy",
		"/api/pdfs/" + id + "/tools/test-odd",
		"/api/pdfs/" + id + "/tools/test%2Dheavy",
		"/api/pdfs/" + id + "/convert?to=test",
		"/api/pdfs/" + id + "/convert?to=%74est",
		"/api/tools/test-upload?name=a.docx",
	} {
		asGuest(t, srv.URL, "POST", path, nil, files, http.StatusForbidden)
		// Without a token, the address for those signed in is closed too.
		res, err := http.Post(srv.URL+path, "", nil)
		if err != nil || res.StatusCode != http.StatusUnauthorized {
			t.Errorf("signed out, %s: %v, %v", path, res.StatusCode, err)
		}
	}
	// Named outside, it is refused before it is read; inside it is checked again.
	for _, tool := range []string{"test-silent", "test-heavy", "test-odd", "convert/test", "test-upload"} {
		guestTool(t, srv.URL, tool, "/api/pdfs", nil, http.StatusForbidden)
	}
	heavy := "/api/pdfs/" + id + "/tools/test-heavy"
	for _, declared := range []string{"test-program", "test-light", "convert/docx"} {
		guestTool(t, inner.URL, declared, heavy, files, http.StatusBadRequest)
		guestTool(t, inner.URL, declared, "/api/pdfs/"+id+"/pages", files, http.StatusBadRequest)
	}
	// Odd spellings find no tool at all.
	for _, path := range []string{
		"/api/pdfs//" + id + "/tools/test-heavy", "/api/pdfs/" + id + "//tools/test-heavy", "/api/pdfs/" + id + "/tools//test-heavy",
		"/api/pdfs/" + id + "/tools/test-heavy/", "/api/pdfs/" + id + "/tools/convert/test", "/api/pdfs/x/../" + id + "/tools/test-heavy",
	} {
		if status := guestStatus(t, inner.URL, "", path, files); status < 400 {
			t.Errorf("%s = %d", path, status)
		}
	}

	// What is open works. One that runs a program has to be named.
	asGuest(t, srv.URL, "POST", "/api/pdfs/"+id+"/tools/test-light", nil, files, http.StatusOK)
	asGuest(t, srv.URL, "POST", "/api/pdfs/"+id+"/convert?to=docx", nil, files, http.StatusOK)
	guestTool(t, inner.URL, "test-light", "/api/pdfs/"+id+"/tools/test-light", files, http.StatusOK)
	guestTool(t, inner.URL, "test-program", "/api/pdfs/"+id+"/tools/test-program", files, http.StatusOK)
	guestTool(t, inner.URL, "", "/api/pdfs/"+id+"/tools/test-program", files, http.StatusBadRequest)
	guestTool(t, inner.URL, "nope", "/api/pdfs/"+id+"/tools/nope", files, http.StatusNotFound)
}

// Every tool that needs sign-in is refused to /api/guest, which never reads a
// token: sending a good one along changes nothing.
func TestTheGuestRouteRefusesEverySignInTool(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	s.WithTools(runner{}, s.pdfWorker, inProcess{s})
	srv := httptest.NewServer(s)
	defer srv.Close()
	files := map[string][]byte{"1-a.pdf": pdf.Sample(false)}

	callers := map[string]string{"no token": srv.URL, "valid token": as(t, s, "signed-guest").url}
	refused := 0
	for id, tool := range registry {
		if tool.Access == Guests {
			continue
		}
		refused++
		for name, url := range callers {
			t.Run(id+"/"+name, func(t *testing.T) {
				// Named in the address, it is refused before the body is read;
				// unnamed, once the worker has read what is asked for.
				guestTool(t, url, id, toolAddress(tool), files, http.StatusForbidden)
				guestTool(t, url, "", toolAddress(tool), files, http.StatusForbidden)
			})
		}
	}
	if refused < 7 { // five formats and two upload tools need sign-in
		t.Fatalf("only %d tools need sign-in", refused)
	}
}

func guestStatus(t *testing.T, url, tool, path string, files map[string][]byte) int {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	form.WriteField("method", "POST")
	form.WriteField("path", path)
	for key, data := range files {
		part, _ := form.CreateFormFile("file:"+key, "blob")
		part.Write(data)
	}
	form.Close()
	res, err := http.Post(url+"/api/guest?tool="+url2.QueryEscape(tool), form.FormDataContentType(), &b)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func guestTool(t *testing.T, url, tool, path string, files map[string][]byte, want int) {
	t.Helper()
	if got := guestStatus(t, url, tool, path, files); got != want {
		t.Errorf("guest %s as %q = %d, want %d", path, tool, got, want)
	}
}

func TestWithoutSignInEveryToolIsOpen(t *testing.T) {
	s := New(testStore(t), "", nil)
	s.WithTools(runner{}, s.pdfWorker, s.guestTools)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client{t, srv.URL}
	id := uploaded(t, c)
	for _, tool := range []string{"test-silent", "test-heavy", "test-odd"} {
		c.tool(id, tool, nil, http.StatusCreated)
	}
	c.call("POST", "/api/pdfs/"+id+"/convert?to=test", nil, http.StatusCreated)
	var out toolAnswer
	// The options, then the file, which may have line breaks too.
	json.Unmarshal(c.call("POST", "/api/tools/test-upload?name=..%2Fmy%20plan.docx", []byte("{\"password\": \"hush\"}\nwo\nrds"), http.StatusOK), &out)
	if out.Info != "my-plan.docx true 6 hush" {
		t.Errorf("upload = %v", out.Info)
	}
	c.call("POST", "/api/tools/test-upload?name=a.docx", []byte("{}\n"), http.StatusOK)
	for _, body := range []string{"", "{}", "words\nwords", "PK\x03\x04"} {
		c.call("POST", "/api/tools/test-upload?name=a.docx", []byte(body), http.StatusBadRequest)
	}
	c.call("POST", "/api/tools/test-light", nil, http.StatusNotFound) // not one that takes a file
	c.call("GET", "/api/tools/", nil, http.StatusMethodNotAllowed)
	// A guest is one here too.
	asGuest(t, srv.URL, "POST", "/api/pdfs/1-a.pdf/tools/test-heavy", nil, map[string][]byte{"1-a.pdf": pdf.Sample(false)}, http.StatusForbidden)
}

func TestAnEncryptedPDFReachesOnlyARawTool(t *testing.T) {
	store := testStore(t)
	s := New(store, "", signIn(t))
	c := as(t, s, "raw-tools")
	locked := bytes.Replace(pdf.Sample(false), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt << >>"), 1)
	if err := storage.PerOwner(store).Put(storage.WithOwner(t.Context(), "raw-tools"), "1-locked.pdf", locked); err != nil {
		t.Fatal(err)
	}
	c.tool("1-locked.pdf", "test-light", nil, http.StatusUnprocessableEntity)
	if out := c.tool("1-locked.pdf", "test-raw", nil, http.StatusOK); out.Info != fmt.Sprintf("locked.pdf true %d", len(locked)) {
		t.Errorf("raw = %v", out.Info)
	}
}

func TestAMissingProgramIsSaidClearly(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	s.WithTools(runner{missing: true}, s.pdfWorker, s.guestTools)
	c := as(t, s, "dan-tools")
	id := uploaded(t, c)
	if body := c.call("POST", "/api/pdfs/"+id+"/tools/test-heavy", nil, http.StatusNotImplemented); !strings.Contains(string(body), "isn’t available on this server") {
		t.Errorf("answer = %s", body)
	}
	guestTool(t, c.url, "test-program", "/api/pdfs/1-a.pdf/tools/test-program", nil, http.StatusNotImplemented)
	c.tool(id, "test-light", nil, http.StatusCreated)

	var health struct {
		Tools map[string]struct{ Guests, Available bool }
	}
	json.Unmarshal(c.call("GET", "/api/health", nil, http.StatusOK), &health)
	for id, want := range map[string][2]bool{
		"convert/docx": {true, true}, "test-light": {true, true}, "test-silent": {false, true}, "test-odd": {false, true}, "test-heavy": {false, false}, "test-program": {true, false},
	} {
		if got, ok := health.Tools[id]; !ok || got.Guests != want[0] || got.Available != want[1] {
			t.Errorf("health of %s = %+v, %t", id, got, ok)
		}
	}
}

func TestToolsAreDeclaredProperly(t *testing.T) {
	for name, tool := range map[string]Tool{
		"no id":              {Run: testTool},
		"an odd id":          {ID: "a/b", Run: testTool},
		"twice":              {ID: "convert/docx", Run: testTool},
		"nothing to run":     {ID: "test-x"},
		"too much time":      {ID: "test-x", Needs: needs, Run: testTool, Limits: ToolLimits{Time: time.Hour}},
		"no time for that":   {ID: "test-x", Run: testTool, Limits: ToolLimits{Time: time.Minute}},
		"an uploaded format": {ID: "convert/x", Upload: true, Run: testTool},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: accepted", name)
				}
			}()
			registerTool(tool)
		}()
	}
}

// Whatever a tool is given, it is over before its worker is stopped.
func TestTheTimeOfAToolFitsItsWorker(t *testing.T) {
	for id, tool := range registry {
		signedIn, guest := pdfTimeout, guestTimeout
		if tool.native() {
			signedIn, guest = maxToolTime+toolGrace, guestToolTime+toolGrace
		}
		if tool.time(false) <= 0 || tool.time(false) >= signedIn || tool.time(true) >= guest {
			t.Errorf("%s gets %s, and %s for a guest", id, tool.time(false), tool.time(true))
		}
	}
}

// One reading of the address decides who may use a tool, where it runs and what
// runs, also in the worker, which gets the address written anew.
func TestAnAddressIsReadOneWay(t *testing.T) {
	const id = "1-a.pdf"
	for address, want := range map[string]struct {
		id, tool string
		ok       bool
	}{
		"/api/pdfs/" + id + "/tools/x":                 {id, "x", true},
		"/api/pdfs/" + id + "/tools/x/":                {id, "x", true},
		"/api/pdfs//" + id + "/tools/x":                {id, "x", true},
		"/api/pdfs/" + id + "/tools/":                  {},
		"/api/pdfs/" + id + "/tools//x":                {id, "/x", true},
		"/api/pdfs/" + id + "/tools/%2Fx":              {id, "/x", true},
		"/api/pdfs/" + id + "/tools%2Fx":               {id, "x", true},
		"/api/pdfs/" + id + "/tools/x%3Fa":             {id, "x?a", true},
		"/api/pdfs/" + id + "/tools/convert/docx":      {id, "", true},
		"/api/pdfs/" + id + "/convert?to=docx":         {id, "convert/docx", true},
		"/api/pdfs/" + id + "/convert/?to=docx":        {id, "convert/docx", true},
		"/api/pdfs/" + id + "/convert?to=docx&to=xlsx": {id, "convert/docx", true},
		"/api/pdfs/" + id + "/convert":                 {id, "convert/", true},
		"/api/pdfs//tools/x":                           {},
		"/api/pdfs/tools/x":                            {},
		"/api/pdfs/" + id + "//tools/x":                {},
		"/api/pdfs/" + id + "/toolsx":                  {},
		"/api/pdfs/" + id:                              {},
		"/api/docs/" + id + "/tools/x":                 {},
		"/api/tools/x":                                 {"", "x", true},
		"/api/tools//x/":                               {"", "x", true},
		"/api/tools":                                   {"", "", true},
	} {
		r, err := http.NewRequest("POST", address, nil)
		if err != nil {
			t.Fatal(err)
		}
		pdfID, tool, ok := toolPath(r)
		if ok != want.ok || ok && (pdfID != want.id || tool != want.tool) {
			t.Errorf("%s = %q, %q, %t", address, pdfID, tool, ok)
		}
		if ok && !opensPDF(r) {
			t.Errorf("%s is not taken to a worker", address)
		}
		target := url2.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery}
		again, err := http.NewRequest("POST", target.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if id2, tool2, ok2 := toolPath(again); id2 != pdfID || tool2 != tool || ok2 != ok {
			t.Errorf("%s is %q, %q, %t in the worker", address, id2, tool2, ok2)
		}
	}

	c := as(t, New(testStore(t), "", signIn(t)), "address-tools")
	pdfID := uploaded(t, c)
	c.call("POST", "/api/pdfs/"+pdfID+"/convert/?to=docx", nil, http.StatusCreated)
	c.call("POST", "/api/pdfs//tools/test-light", nil, http.StatusBadRequest)
}

// The real chain: the server, its worker, the sandbox and a program in it.
func TestToolsRunProgramsFromBothWorkers(t *testing.T) {
	sandbox := native.NewSandbox()
	if err := sandbox.Check(); err != nil {
		if os.Getenv("TINYPDF_REQUIRE_TOOLS") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	signedIn, guests := NewToolSubprocess(os.Args[0], PDFWorkerArg), NewGuestToolSubprocess(os.Args[0], GuestWorkerArg)
	s := New(testStore(t), "", signIn(t)).WithTools(sandbox, signedIn, guests).
		WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg)).WithGuestRunner(NewSubprocess(os.Args[0], GuestWorkerArg))
	c := as(t, s, "fay-tools")
	id := uploaded(t, c)

	if out := c.tool(id, "test-heavy", options("run"), http.StatusCreated); len(out.Files) != 1 || out.Files[0].Name != "a-run.pdf" {
		t.Errorf("signed in: %+v", out)
	}
	c.tool(id, "test-light", nil, http.StatusCreated)
	files := map[string][]byte{"1-a.pdf": pdf.Sample(false)}
	guestTool(t, c.url, "test-program", "/api/pdfs/1-a.pdf/tools/test-program", files, http.StatusOK)
	guestTool(t, c.url, "test-program", "/api/pdfs/1-a.pdf/tools/test-heavy", files, http.StatusBadRequest)
	asGuest(t, c.url, "POST", "/api/pdfs/1-a.pdf/tools/test-heavy", nil, files, http.StatusForbidden)

	// A worker killed with a program running gives its place back.
	killWhileRunning(t, s, "fay-tools", id)
	c.tool(id, "test-heavy", options("run"), http.StatusCreated)
}

// Tools that take their time have places of their own, and don't take the turn
// of the caller's changes until they have something to store.
func TestSlowToolsHoldNobodyUp(t *testing.T) {
	tools := NewToolSubprocess(os.Args[0], "pdf-hangs")
	tools.wait = 200 * time.Millisecond
	s := New(testStore(t), "", signIn(t)).WithTools(runner{}, tools, nil).WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	users := []client{as(t, s, "gil-tools"), as(t, s, "hal-tools"), as(t, s, "ivy-tools")}
	ids := make([]string, len(users))
	for i, c := range users {
		ids[i] = uploaded(t, c)
	}
	for i := range toolWorkers {
		go func() {
			req, _ := http.NewRequestWithContext(ctx, "POST", users[i].url+"/api/pdfs/"+ids[i]+"/tools/test-heavy", nil)
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		}()
	}
	for end := time.Now().Add(5 * time.Second); len(tools.slots) < toolWorkers && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	users[2].tool(ids[2], "test-heavy", nil, http.StatusServiceUnavailable)
	for i, c := range users {
		c.call("GET", "/api/pdfs/"+ids[i]+"/fields", nil, http.StatusOK)
		c.call("PUT", "/api/pdfs/"+ids[i]+"/fields", map[string]string{"name": "Linus"}, http.StatusOK)
		c.tool(ids[i], "test-light", nil, http.StatusCreated)
	}
}

func TestAToolStoresInTheCallersTurn(t *testing.T) {
	var edits turns
	files := &inTurn{Storage: testStore(t), turns: &edits, owner: "ana"}
	if _, err := files.List(t.Context(), "none"); err != nil {
		t.Fatal(err)
	}
	free := func() bool {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		done, ok := edits.take(ctx, "ana")
		if ok {
			done()
		}
		return ok
	}
	if !free() {
		t.Error("reading took the turn")
	}
	if err := files.Room(t.Context(), 1); err != nil || free() {
		t.Errorf("asking for room did not take the turn: %v", err)
	}
	files.release()
	if !free() {
		t.Error("the turn was not given back")
	}
}

func TestASentFileKeepsItsExtension(t *testing.T) {
	for raw, want := range map[string]string{
		"../my plan.docx": "my-plan.docx", "報告.docx": "document.docx", ".docx": "document.docx", "año.v2.PNG": "a-o.v2.PNG",
		"plan": "plan", "plan.": "plan", "": "document", "a.b/c": "c", "a.表": "a",
	} {
		if got := safeName(raw); got != want {
			t.Errorf("safeName(%q) = %q, want %q", raw, got, want)
		}
	}
}
