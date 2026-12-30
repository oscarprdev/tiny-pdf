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

// testProgram is what it does when it is run: it copies its input, or hangs.
func testProgram(args []string) {
	if args[0] == "hang" {
		time.Sleep(time.Minute)
	}
	data, _ := os.ReadFile("in/a.pdf")
	os.WriteFile("out/a.pdf", data, 0o600)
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
	return &ToolResult{Info: fmt.Sprintf("%s %t %d", in.Name, in.Doc == nil, len(in.Data))}, nil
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
	c.tool(id, "", nil, http.StatusNotFound)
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
	json.Unmarshal(c.call("POST", "/api/tools/test-upload?name=..%2Fmy%20plan.docx", []byte("words"), http.StatusOK), &out)
	if out.Info != "my-plan.docx true 5" {
		t.Errorf("upload = %v", out.Info)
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
		"too much time":      {ID: "test-x", Run: testTool, Limits: ToolLimits{Time: time.Hour}},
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
	signedIn.timeout = time.Second
	c.tool(id, "test-heavy", options("hang"), http.StatusUnprocessableEntity)
	signedIn.timeout = time.Minute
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
