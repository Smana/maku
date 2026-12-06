// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func spec() JobSpec {
	return JobSpec{Namespace: "agent-factory", Image: "ghcr.io/x/skillspector@sha256:" + strings.Repeat("a", 64),
		ServiceAccount: "maku-skill-scan", Timeout: 3 * time.Minute, MaxInputBytes: 4 << 20}
}

func TestBuildIsolation(t *testing.T) {
	o, err := Build(Input{Repo: "smana/x", Number: 7, Head: strings.Repeat("b", 40),
		Files: map[string][]byte{"chart-bump/SKILL.md": []byte("x"), "chart-bump/scripts/a.sh": {0xff, 0x00}}}, spec())
	if err != nil {
		t.Fatal(err)
	}
	ps := o.Job.Spec.Template.Spec
	switch {
	case ps.AutomountServiceAccountToken == nil || *ps.AutomountServiceAccountToken:
		t.Error("service account token mounted")
	case ps.RestartPolicy != "Never" || *o.Job.Spec.BackoffLimit != 0:
		t.Error("retries")
	case *o.Job.Spec.ActiveDeadlineSeconds != 180:
		t.Error("deadline")
	case len(ps.Containers) != 1 || len(ps.Containers[0].Env) != 0 || len(ps.Containers[0].EnvFrom) != 0:
		t.Error("credentials or env in a static scan")
	case !*ps.Containers[0].SecurityContext.ReadOnlyRootFilesystem || *ps.Containers[0].SecurityContext.AllowPrivilegeEscalation:
		t.Error("security context")
	}
	for _, m := range ps.Containers[0].VolumeMounts {
		if m.MountPath == "/skills" && !m.ReadOnly {
			t.Error("input writable")
		}
	}
	if !strings.Contains(strings.Join(ps.Containers[0].Args, " "), "--no-llm") {
		t.Error("the model stage is not in plan 4")
	}
	if o.Job.Spec.Template.Labels[LabelKey] == "" {
		t.Error("the pod lacks the label the chart's deny policy selects")
	}
	if o.ConfigMaps[0].BinaryData["f0001"] == nil {
		t.Error("binary file not in binaryData")
	}
}

func TestBuildHardening(t *testing.T) {
	o, err := Build(Input{Repo: "smana/x", Number: 7, Head: "h", Files: map[string][]byte{"a/SKILL.md": []byte("x")}},
		func() JobSpec { s := spec(); s.RuntimeClass = "gvisor"; return s }())
	if err != nil {
		t.Fatal(err)
	}
	name := Name("smana/x", 7, "h")
	ps := o.Job.Spec.Template.Spec
	c := ps.Containers[0]
	sc := c.SecurityContext
	args := strings.Join(c.Args, " ")
	checks := []struct {
		name string
		ok   bool
	}{
		{"job named and namespaced", o.Job.Name == name && o.Job.Namespace == "agent-factory"},
		{"job, pod and configmaps labelled", o.Job.Labels[LabelKey] == name && ps.Containers != nil &&
			o.Job.Spec.Template.Labels[LabelKey] == name && o.ConfigMaps[0].Labels[LabelKey] == name},
		{"configmap named and namespaced", o.ConfigMaps[0].Name == name+"-0" && o.ConfigMaps[0].Namespace == "agent-factory"},
		{"service account", ps.ServiceAccountName == "maku-skill-scan"},
		{"no service links", ps.EnableServiceLinks != nil && !*ps.EnableServiceLinks},
		{"runtime class", ps.RuntimeClassName != nil && *ps.RuntimeClassName == "gvisor"},
		{"ttl", o.Job.Spec.TTLSecondsAfterFinished != nil && *o.Job.Spec.TTLSecondsAfterFinished == 300},
		{"non-root", sc.RunAsNonRoot != nil && *sc.RunAsNonRoot && sc.RunAsUser != nil && *sc.RunAsUser == 65532},
		{"drop all", sc.Capabilities != nil && len(sc.Capabilities.Drop) == 1 && sc.Capabilities.Drop[0] == "ALL" && len(sc.Capabilities.Add) == 0},
		{"seccomp", sc.SeccompProfile != nil && sc.SeccompProfile.Type == "RuntimeDefault"},
		{"privileged off", sc.Privileged == nil || !*sc.Privileged},
		{"limits", c.Resources.Limits.Cpu().Cmp(resource.MustParse("1")) == 0 && c.Resources.Limits.Memory().Cmp(resource.MustParse("512Mi")) == 0},
		{"requests", c.Resources.Requests.Cpu().Cmp(resource.MustParse("250m")) == 0 && c.Resources.Requests.Memory().Cmp(resource.MustParse("256Mi")) == 0},
		{"image", c.Image == spec().Image},
		{"shell", len(c.Command) == 2 && c.Command[0] == "/bin/sh" && c.Command[1] == "-c" && len(c.Args) == 1},
		// R3: the projected volume is a symlink farm SkillSpector refuses; the wrapper copies first.
		{"copies before scanning", strings.HasPrefix(args, "mkdir /tmp/in && cp -rL /skills/* /tmp/in/ ")},
		{"scans the copy", strings.Contains(args, "skillspector scan /tmp/in --recursive --max-skills 4 --no-llm --format json -o /out/report.json")},
		{"no secret volume", func() bool {
			for _, v := range ps.Volumes {
				if v.Secret != nil || v.HostPath != nil {
					return false
				}
			}
			return true
		}()},
	}
	for _, ch := range checks {
		if !ch.ok {
			t.Errorf("%s", ch.name)
		}
	}
}

func TestBuildVolumes(t *testing.T) {
	o, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: map[string][]byte{
		"b/SKILL.md": []byte("b"), "a/SKILL.md": []byte("a"), "a/scripts/x.sh": []byte("x")}}, spec())
	if err != nil {
		t.Fatal(err)
	}
	ps := o.Job.Spec.Template.Spec
	vols := map[string]int{}
	for i, v := range ps.Volumes {
		vols[v.Name] = i
	}
	skills := ps.Volumes[vols["skills"]].Projected
	if skills == nil || len(skills.Sources) != len(o.ConfigMaps) || *skills.DefaultMode != 0o444 {
		t.Fatalf("skills volume = %+v", skills)
	}
	got := map[string]string{}
	for _, src := range skills.Sources {
		for _, it := range src.ConfigMap.Items {
			got[it.Key] = it.Path
		}
	}
	want := map[string]string{"f0000": "a/SKILL.md", "f0001": "a/scripts/x.sh", "f0002": "b/SKILL.md"}
	for k, p := range want {
		if got[k] != p {
			t.Errorf("item %s -> %q, want %q", k, got[k], p)
		}
	}
	if o.ConfigMaps[0].Data["f0001"] != "x" {
		t.Errorf("utf-8 file not in data: %v", o.ConfigMaps[0].Data)
	}
	tmp := ps.Volumes[vols["tmp"]].EmptyDir
	if tmp == nil || tmp.SizeLimit.Cmp(*resource.NewQuantity(2*spec().MaxInputBytes, resource.BinarySI)) < 0 {
		t.Errorf("tmp emptyDir %+v smaller than twice the input cap", tmp)
	}
	if ps.Volumes[vols["out"]].EmptyDir == nil {
		t.Error("no out emptyDir")
	}
	big := spec()
	big.MaxInputBytes = 32 << 20
	o, err = Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: map[string][]byte{"a/SKILL.md": []byte("a")}}, big)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range o.Job.Spec.Template.Spec.Volumes {
		if v.Name == "tmp" && v.EmptyDir.SizeLimit.Cmp(*resource.NewQuantity(64<<20, resource.BinarySI)) < 0 {
			t.Errorf("tmp %s for a 32 MiB cap", v.EmptyDir.SizeLimit)
		}
	}
}

func TestBuildRejectsPaths(t *testing.T) {
	for _, p := range []string{
		"SKILL.md", "/a/SKILL.md", "a/../b/x", "../a/x", "a/./x", "a//x", "a/x/", "./a/x", "a/..",
		".hidden/SKILL.md", "a\\b/x", "a/x\x00y", "a/x\ny", "", "a/" + strings.Repeat("x", 300), "a/x\x00",
	} {
		t.Run(p, func(t *testing.T) {
			_, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: map[string][]byte{p: []byte("x")}}, spec())
			if !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("err = %v, want ErrInvalidPath", err)
			}
		})
	}
	for _, p := range []string{"a/SKILL.md", "chart-bump/scripts/.env.example", "a/b c/d.md"} {
		t.Run("ok "+p, func(t *testing.T) {
			if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: map[string][]byte{p: []byte("x")}}, spec()); err != nil {
				t.Fatal(err)
			}
		})
	}
	conflict := map[string][]byte{"a/x": []byte("1"), "a/x/y": []byte("2")}
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: conflict}, spec()); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("a file that is also a directory: err = %v, want ErrInvalidPath", err)
	}
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c"}, spec()); err == nil {
		t.Fatal("an empty input builds a Job")
	}
}

func TestBuildChunks(t *testing.T) {
	files := map[string][]byte{}
	for i := range 6 {
		files["s/f"+string(rune('a'+i))] = make([]byte, 250<<10)
	}
	o, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: files}, spec())
	if err != nil {
		t.Fatal(err)
	}
	if len(o.ConfigMaps) < 2 {
		t.Fatalf("%d ConfigMaps, want the input split", len(o.ConfigMaps))
	}
	for _, cm := range o.ConfigMaps {
		n := 0
		for _, v := range cm.BinaryData {
			n += len(v)
		}
		for _, v := range cm.Data {
			n += len(v)
		}
		if n > ChunkBytes {
			t.Fatalf("ConfigMap %s holds %d bytes", cm.Name, n)
		}
	}
	files["s/big"] = make([]byte, 4<<20)
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: files}, spec()); !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("err = %v, want ErrInputTooLarge", err)
	}
	one := map[string][]byte{"s/x": make([]byte, ChunkBytes+1)}
	s := spec()
	s.MaxInputBytes = 8 << 20
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: one}, s); !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("one file over a chunk: err = %v, want ErrInputTooLarge", err)
	}
}

func TestName(t *testing.T) {
	head := strings.Repeat("b", 40)
	a, b := Name("r/r", 1, head), Name("r/r", 1, head[:39]+"c")
	if a == b || !strings.HasPrefix(a, "skill-scan-") || len(a) < len("skill-scan-")+24 {
		t.Fatalf("Name = %q %q", a, b)
	}
	if a != Name("r/r", 1, head) || a == Name("r/r", 11, head) || Name("r/r1", 1, "c") == Name("r/r", 11, "c") {
		t.Fatal("Name not deterministic or collides on a shifted separator")
	}
	dns := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	if !dns.MatchString(Name("Evil/Repo..\x00", -1, "../../x")) {
		t.Fatal("Name not DNS-1123")
	}
	// The longest ConfigMap name: MaxFiles files of one chunk each.
	if n := len(fmt.Sprintf("%s-%d", a, MaxFiles-1)); n > 63 {
		t.Fatalf("the longest ConfigMap name is %d chars", n)
	}
}

func TestMatches(t *testing.T) {
	head := strings.Repeat("b", 40)
	o, err := Build(Input{Repo: "smana/x", Number: 7, Head: head, Files: map[string][]byte{"a/SKILL.md": []byte("x")}}, spec())
	if err != nil {
		t.Fatal(err)
	}
	if o.Job.Spec.Template.Annotations[AnnotationHead] != head {
		t.Error("pod template lacks the head annotation")
	}
	bare := o.Job.DeepCopy()
	bare.Annotations = nil
	for _, tc := range []struct {
		name   string
		job    *batchv1.Job
		repo   string
		number int
		head   string
		want   bool
	}{
		{"own input", o.Job, "smana/x", 7, head, true},
		{"other repo", o.Job, "smana/y", 7, head, false},
		{"other number", o.Job, "smana/x", 8, head, false},
		{"other head", o.Job, "smana/x", 7, head[:39] + "c", false},
		{"no annotations", bare, "smana/x", 7, head, false},
		{"nil job", nil, "smana/x", 7, head, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Matches(tc.job, tc.repo, tc.number, tc.head); got != tc.want {
				t.Fatalf("Matches = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBuildLimits(t *testing.T) {
	one := map[string][]byte{"a/SKILL.md": []byte("x")}
	short := spec()
	short.Timeout = 500 * time.Millisecond
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: one}, short); err == nil {
		t.Error("a sub-second timeout builds a Job with activeDeadlineSeconds 0")
	}
	long := "a/" + strings.Repeat("d/", 600) + "x"
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: map[string][]byte{long: []byte("x")}}, spec()); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("a %d-byte path: err = %v, want ErrInvalidPath", len(long), err)
	}
	many := map[string][]byte{}
	for i := range MaxFiles + 1 {
		many[fmt.Sprintf("a/f%d", i)] = []byte("x")
	}
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: many}, spec()); !errors.Is(err, ErrInputTooLarge) {
		t.Errorf("%d files: err = %v, want ErrInputTooLarge", len(many), err)
	}
	delete(many, "a/f0")
	if _, err := Build(Input{Repo: "r/r", Number: 1, Head: "c", Files: many}, spec()); err != nil {
		t.Errorf("MaxFiles files: %v", err)
	}
}
