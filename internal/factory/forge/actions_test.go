// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// actionsRig serves two runs of dead-links.yaml, run 7's findings artifact, and the storage
// GitHub redirects its download to: a path off the API, which must never see the token.
func actionsRig(t *testing.T) *rig {
	r := newRig(t)
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	w, _ := zw.Create("findings.json")
	_, _ = io.WriteString(w, `[{"file":"docs/a.md","line":3,"url":"https://example.com/gone","status":"404"}]`)
	_ = zw.Close()
	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
	mux.HandleFunc("GET /repos/Smana/demo/actions/workflows/dead-links.yaml/runs", r.gh.authed(func(w http.ResponseWriter, req *http.Request) {
		if q := req.URL.Query(); q.Get("branch") != "main" || q.Get("status") != "completed" {
			t.Errorf("runs query %v", q)
		}
		_, _ = io.WriteString(w, `{"total_count":2,"workflow_runs":[
		  {"id":6,"event":"schedule","head_branch":"main","conclusion":"success","created_at":"2026-10-21T04:23:00Z","triggering_actor":{"login":"Smana"}},
		  {"id":7,"event":"workflow_dispatch","head_branch":"main","conclusion":"success","created_at":"2026-10-22T04:23:00Z","triggering_actor":{"login":"Smana"}}]}`)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/actions/runs/7/artifacts", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"total_count":2,"artifacts":[{"id":70,"name":"findings","expired":true},{"id":71,"name":"findings","expired":false}]}`)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/actions/artifacts/71/zip", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", r.gh.srv.URL+"/storage/71.zip?sig=x")
		w.WriteHeader(http.StatusFound)
	}))
	mux.HandleFunc("GET /storage/71.zip", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" {
			t.Error("the installation token reached the artifact storage")
		}
		_, _ = w.Write(zipped.Bytes())
	})
	return r
}

// forge_read (HR35): a failed job's log is its tail, at most 64 KiB, sanitised, read from the
// storage GitHub redirects to without the installation token.
func TestFailedJobLog(t *testing.T) {
	r := actionsRig(t)
	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
	mux.HandleFunc("GET /repos/Smana/demo/actions/jobs/9/logs", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", r.gh.srv.URL+"/storage/job9.log?sig=x")
		w.WriteHeader(http.StatusFound)
	}))
	mux.HandleFunc("GET /storage/job9.log", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" {
			t.Error("the installation token reached the log storage")
		}
		_, _ = io.WriteString(w, strings.Repeat("é", maxJobLog)) // two bytes each: the head must go
		_, _ = io.WriteString(w, "\nFAIL: TestX\u200b\n")
	})
	got, err := r.g.FailedJobLog(t.Context(), 9)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > maxJobLog || !strings.HasSuffix(got, "FAIL: TestX\n") || strings.Contains(got, "\u200b") || !utf8.ValidString(got) {
		t.Fatalf("%d bytes, tail %q", len(got), got[max(0, len(got)-20):])
	}
	if _, err := r.g.FailedJobLog(t.Context(), 10); err == nil {
		t.Fatal("a job GitHub does not know is an error")
	}
}

func TestWorkflowRunsNewestFirst(t *testing.T) {
	r := actionsRig(t)
	runs, err := r.g.WorkflowRuns(t.Context(), "dead-links.yaml")
	if err != nil || len(runs) != 2 || runs[0].ID != 7 || runs[0].Event != "workflow_dispatch" || runs[0].Actor != "Smana" ||
		runs[1].Branch != "main" || runs[1].Conclusion != "success" {
		t.Fatalf("%+v %v", runs, err)
	}
}

func TestRunArtifactReadsTheFileFromStorage(t *testing.T) {
	r := actionsRig(t)
	b, err := r.g.RunArtifact(t.Context(), 7, "findings", "findings.json")
	if err != nil || !bytes.Contains(b, []byte(`"status":"404"`)) {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := r.g.RunArtifact(t.Context(), 7, "findings", "other.json"); err == nil {
		t.Error("a file the zip does not hold is an error")
	}
	if _, err := r.g.RunArtifact(t.Context(), 7, "sarif", "x"); err == nil {
		t.Error("an artifact the run does not hold is an error")
	}
}

// A check run's ID is its job's: the job names the run, and the run the workflow file behind it.
func TestJobRunNamesTheWorkflowFile(t *testing.T) {
	r := actionsRig(t)
	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
	mux.HandleFunc("GET /repos/Smana/demo/actions/jobs/9", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, proofJob)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/actions/runs/7", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, proofRun(`"repository":{"id":1},"head_repository":{"id":1}`))
	}))
	run, err := r.g.JobRun(t.Context(), 9)
	if err != nil || run.ID != 7 || run.Path != ".github/workflows/rendered-proof.yaml" || run.Event != "pull_request" {
		t.Fatalf("%+v %v", run, err)
	}
	if _, err := r.g.JobRun(t.Context(), 10); !errors.Is(err, ErrArtifact) {
		t.Fatalf("a job GitHub no longer has: %v", err)
	}
	if _, err := r.g.RunArtifact(t.Context(), 7, ProofArtifact, "proof.json"); !errors.Is(err, ErrArtifact) {
		t.Fatalf("a run without the artifact: %v", err)
	}
}

// proofJob is job 9 of run 7 as GitHub shows a job a runner ran.
const proofJob = `{"id":9,"run_id":7,"runner_id":1000120929,"steps":[{"name":"Set up job","number":1}]}`

// proofRun is run 7, of the repositories given.
func proofRun(repos string) string {
	return `{"id":7,"event":"pull_request","path":".github/workflows/rendered-proof.yaml","conclusion":"success",` + repos + `}`
}

// jobRig is actionsRig with job 9 and run 7 answering as given; "" is a 404.
func jobRig(t *testing.T, job, run string) *rig {
	t.Helper()
	r := actionsRig(t)
	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
	for path, body := range map[string]string{"jobs/9": job, "runs/7": run} {
		mux.HandleFunc("GET /repos/Smana/demo/actions/"+path, r.gh.authed(func(w http.ResponseWriter, req *http.Request) {
			if body == "" {
				http.NotFound(w, req)
				return
			}
			_, _ = io.WriteString(w, body)
		}))
	}
	return r
}

// Only a job a runner ran, of a run of a branch of this repository, names a workflow. A check
// created through the API with GITHUB_TOKEN answers as a job too, of an unrelated run, with no
// step and no runner. A fork's pull request runs the workflow file as the fork wrote it.
func TestJobRunRefusesWhatNoWorkflowOfThisRepositoryRan(t *testing.T) {
	ours := proofRun(`"repository":{"id":1},"head_repository":{"id":1}`)
	for name, c := range map[string]struct{ job, run string }{
		"a check created through the API": {`{"id":9,"run_id":7,"runner_id":null,"steps":[]}`, ours},
		"a job without a step":            {`{"id":9,"run_id":7,"runner_id":5,"steps":[]}`, ours},
		"a job without a runner":          {`{"id":9,"run_id":7,"runner_id":0,"steps":[{"number":1}]}`, ours},
		"a fork":                          {proofJob, proofRun(`"repository":{"id":1},"head_repository":{"id":2,"full_name":"Smana/demo"}`)},
		"no head repository":              {proofJob, proofRun(`"repository":{"id":1}`)},
		"no repository":                   {proofJob, proofRun(`"head_repository":{"id":1}`)},
		"neither":                         {proofJob, proofRun(`"head_branch":"x"`)},
		"a run deleted after its job":     {proofJob, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := jobRig(t, c.job, c.run)
			if run, err := r.g.JobRun(t.Context(), 9); !errors.Is(err, ErrArtifact) || run.Path != "" {
				t.Fatalf("%+v %v", run, err)
			}
		})
	}
}

// A run whose head is another repository's is a fork's, and told apart from a run that cannot be
// read, also when its job had no runner because it was skipped or is waiting. A run that does not name both
// repositories is no fork's for certain.
func TestJobRunTellsAForksRun(t *testing.T) {
	idle := func(s string) string { return `{"id":9,"run_id":7,"runner_id":null,"steps":[],` + s + `}` }
	skipped := idle(`"status":"completed","conclusion":"skipped"`)
	fork := proofRun(`"repository":{"id":1},"head_repository":{"id":2}`)
	for name, c := range map[string]struct {
		job, run string
		fork     bool
	}{
		"a fork's":          {proofJob, fork, true},
		"a fork's, skipped": {skipped, fork, true},
		"a fork's, queued":  {idle(`"status":"queued"`), fork, true},
		// A check created through the API answers as a job of an unrelated run, a fork's too.
		"a fork's, green, no runner": {idle(`"status":"completed","conclusion":"success"`), fork, false},
		"a fork's, of no status":     {idle(`"conclusion":null`), fork, false},
		"ours, no runner":            {skipped, proofRun(`"repository":{"id":1},"head_repository":{"id":1}`), false},
		"no head repository":         {proofJob, proofRun(`"repository":{"id":1}`), false},
		"no repository":              {proofJob, proofRun(`"head_repository":{"id":2}`), false},
		"a run deleted since":        {proofJob, "", false},
		"a job deleted since":        {"", fork, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := jobRig(t, c.job, c.run).g.JobRun(t.Context(), 9)
			if !errors.Is(err, ErrArtifact) || errors.Is(err, ErrForkRun) != c.fork {
				t.Fatalf("%v, want a fork's: %v", err, c.fork)
			}
		})
	}
}

// A refusal of GitHub's that a later try may not repeat is never ErrArtifact.
func TestProofReadsThatAreRetried(t *testing.T) {
	const list = `{"total_count":1,"artifacts":[{"id":81,"name":"maku-proof"}]}`
	for _, step := range []string{"jobs/9", "runs/7", "runs/8/artifacts", "artifacts/81/zip"} {
		for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
			t.Run(fmt.Sprintf("%s %d", step, status), func(t *testing.T) {
				r := actionsRig(t)
				mux := r.gh.srv.Config.Handler.(*http.ServeMux)
				for path, body := range map[string]string{"jobs/9": proofJob, "runs/7": "", "runs/8/artifacts": list, "artifacts/81/zip": ""} {
					mux.HandleFunc("GET /repos/Smana/demo/actions/"+path, r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
						if path == step {
							w.WriteHeader(status)
							return
						}
						_, _ = io.WriteString(w, body)
					}))
				}
				var err error
				if step == "jobs/9" || step == "runs/7" {
					_, err = r.g.JobRun(t.Context(), 9)
				} else {
					_, err = r.g.RunArtifact(t.Context(), 8, ProofArtifact, "proof.json")
				}
				if err == nil || errors.Is(err, ErrArtifact) {
					t.Fatalf("%v", err)
				}
			})
		}
	}
}

// An artifact deleted or expired between the listing and the download is gone for good.
func TestRunArtifactGoneAtDownload(t *testing.T) {
	for _, at := range []string{"api", "storage"} {
		for _, status := range []int{http.StatusNotFound, http.StatusGone} {
			t.Run(fmt.Sprintf("%s %d", at, status), func(t *testing.T) {
				r := actionsRig(t)
				mux := r.gh.srv.Config.Handler.(*http.ServeMux)
				mux.HandleFunc("GET /repos/Smana/demo/actions/runs/8/artifacts", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = io.WriteString(w, `{"total_count":1,"artifacts":[{"id":81,"name":"maku-proof"}]}`)
				}))
				mux.HandleFunc("GET /repos/Smana/demo/actions/artifacts/81/zip", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
					if at == "api" {
						w.WriteHeader(status)
						return
					}
					w.Header().Set("Location", r.gh.srv.URL+"/storage/81.zip?sig=x")
					w.WriteHeader(http.StatusFound)
				}))
				mux.HandleFunc("GET /storage/81.zip", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
				if _, err := r.g.RunArtifact(t.Context(), 8, ProofArtifact, "proof.json"); !errors.Is(err, ErrArtifact) {
					t.Fatalf("%v", err)
				}
			})
		}
	}
}

// The listing is followed past its first page, within maxArtifactPages.
func TestRunArtifactFollowsTheListingsPages(t *testing.T) {
	for name, c := range map[string]struct {
		pages int
		says  string // "" reads the newest artifact, on the last page
	}{
		"the newest is on the last page": {pages: maxArtifactPages},
		"more pages than are read":       {pages: maxArtifactPages + 1, says: "more than 1000 artifacts"},
	} {
		t.Run(name, func(t *testing.T) {
			r := actionsRig(t)
			mux := r.gh.srv.Config.Handler.(*http.ServeMux)
			mux.HandleFunc("GET /repos/Smana/demo/actions/runs/8/artifacts", r.gh.authed(func(w http.ResponseWriter, req *http.Request) {
				n, _ := strconv.Atoi(req.URL.Query().Get("page"))
				page := max(1, n)
				if page < c.pages {
					w.Header().Set("Link", fmt.Sprintf(`<%s%s?page=%d>; rel="next"`, r.gh.srv.URL, req.URL.Path, page+1))
				}
				id := 90 // an older one on every page but the last
				if page == c.pages {
					id = 71
				}
				_, _ = fmt.Fprintf(w, `{"artifacts":[{"id":%d,"name":"findings","created_at":"2026-10-%02dT00:00:00Z"}]}`, id, page)
			}))
			b, err := r.g.RunArtifact(t.Context(), 8, "findings", "findings.json")
			if c.says == "" {
				if err != nil || len(b) == 0 {
					t.Fatalf("%q %v", b, err)
				}
				return
			}
			if !errors.Is(err, ErrArtifact) || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("%v", err)
			}
		})
	}
}

// What a proof's artifact may hold: its one file, unexpired, within the bound once unpacked.
func TestRunArtifactRefusesAProofItCannotTrust(t *testing.T) {
	archive := func(files ...[2]string) []byte {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		for _, f := range files {
			w, _ := zw.Create(f[0])
			_, _ = io.WriteString(w, f[1])
		}
		_ = zw.Close()
		return b.Bytes()
	}
	for name, c := range map[string]struct {
		zipped  []byte
		expired bool
	}{
		"a damaged zip":                {zipped: []byte("PK\x03\x04 cut short")},
		"a second file":                {zipped: archive([2]string{"proof.json", "{}"}, [2]string{"other.json", "{}"})},
		"the file twice":               {zipped: archive([2]string{"proof.json", "{}"}, [2]string{"proof.json", "{}"})},
		"over the bound once unpacked": {zipped: archive([2]string{"proof.json", strings.Repeat("0", maxArtifactBytes+1)})},
		"expired":                      {zipped: archive([2]string{"proof.json", "{}"}), expired: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := actionsRig(t)
			mux := r.gh.srv.Config.Handler.(*http.ServeMux)
			mux.HandleFunc("GET /repos/Smana/demo/actions/runs/8/artifacts", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"total_count":1,"artifacts":[{"id":81,"name":"maku-proof","expired":%t}]}`, c.expired)
			}))
			mux.HandleFunc("GET /repos/Smana/demo/actions/artifacts/81/zip", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", r.gh.srv.URL+"/storage/81.zip?sig=x")
				w.WriteHeader(http.StatusFound)
			}))
			mux.HandleFunc("GET /storage/81.zip", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(c.zipped) })
			if b, err := r.g.RunArtifact(t.Context(), 8, "maku-proof", "proof.json"); !errors.Is(err, ErrArtifact) || len(b) != 0 {
				t.Fatalf("%d bytes, %v", len(b), err)
			}
		})
	}
}

// storageRig is actionsRig with run 7's storage answering as serve says.
func storageRig(t *testing.T, serve http.HandlerFunc) *rig {
	t.Helper()
	r := actionsRig(t)
	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
	mux.HandleFunc("GET /repos/Smana/demo/actions/runs/8/artifacts", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"total_count":1,"artifacts":[{"id":81,"name":"findings","expired":false}]}`)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/actions/artifacts/81/zip", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", r.gh.srv.URL+"/storage/81.zip?sig=x")
		w.WriteHeader(http.StatusFound)
	}))
	mux.HandleFunc("GET /storage/81.zip", serve)
	return r
}

// The download is bounded: a body past maxArtifactBytes is refused, not read whole.
func TestRunArtifactRefusesAnOversizedDownload(t *testing.T) {
	r := storageRig(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, maxArtifactBytes+1))
	})
	if b, err := r.g.RunArtifact(t.Context(), 8, "findings", "findings.json"); err == nil || len(b) != 0 {
		t.Fatalf("a download over %d bytes is refused: %d bytes, %v", maxArtifactBytes, len(b), err)
	}
}

// A small zip whose entry inflates past the cap (a zip bomb) is refused: stored zeros compress
// to a few KiB, so only the bound on the decompressed read stops it.
func TestRunArtifactRefusesAZipThatInflatesPastTheCap(t *testing.T) {
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "findings.json", Method: zip.Deflate})
	_, _ = w.Write(make([]byte, maxArtifactBytes+1))
	_ = zw.Close()
	if zipped.Len() > 64<<10 {
		t.Fatalf("the fixture must be small, is %d bytes", zipped.Len())
	}
	r := storageRig(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(zipped.Bytes()) })
	if b, err := r.g.RunArtifact(t.Context(), 8, "findings", "findings.json"); err == nil || len(b) != 0 {
		t.Fatalf("an entry inflating past %d bytes is refused: %d bytes, %v", maxArtifactBytes, len(b), err)
	}
}

// A storage answer other than 200 is an error, never a body to parse.
func TestRunArtifactRefusesANon200Storage(t *testing.T) {
	r := storageRig(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `[]`)
	})
	if b, err := r.g.RunArtifact(t.Context(), 8, "findings", "findings.json"); err == nil || len(b) != 0 {
		t.Fatalf("a 403 from storage is an error: %q %v", b, err)
	}
}

// A re-run leaves several unexpired artifacts of one name, in any order: the newest is read.
func TestRunArtifactReadsTheNewestOfSeveral(t *testing.T) {
	r := actionsRig(t)
	mux := r.gh.srv.Config.Handler.(*http.ServeMux)
	mux.HandleFunc("GET /repos/Smana/demo/actions/runs/9/artifacts", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"total_count":3,"artifacts":[
		  {"id":91,"name":"findings","expired":false,"created_at":"2026-10-22T04:30:00Z"},
		  {"id":92,"name":"findings","expired":false,"created_at":"2026-10-23T04:30:00Z"},
		  {"id":93,"name":"findings","expired":false,"created_at":"2026-10-21T04:30:00Z"}]}`)
	}))
	for _, id := range []string{"91", "92", "93"} {
		mux.HandleFunc("GET /repos/Smana/demo/actions/artifacts/"+id+"/zip", r.gh.authed(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", r.gh.srv.URL+"/storage/"+id+".zip")
			w.WriteHeader(http.StatusFound)
		}))
		mux.HandleFunc("GET /storage/"+id+".zip", func(w http.ResponseWriter, _ *http.Request) {
			var zipped bytes.Buffer
			zw := zip.NewWriter(&zipped)
			f, _ := zw.Create("findings.json")
			_, _ = io.WriteString(f, `"`+id+`"`)
			_ = zw.Close()
			_, _ = w.Write(zipped.Bytes())
		})
	}
	b, err := r.g.RunArtifact(t.Context(), 9, "findings", "findings.json")
	if err != nil || string(b) != `"92"` {
		t.Fatalf("the artifact created last: %q %v", b, err)
	}
}
