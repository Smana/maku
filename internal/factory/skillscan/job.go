// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ChunkBytes bounds one input ConfigMap's file bytes, under the API server's 1 MiB object cap.
const ChunkBytes = 768 << 10

// LabelKey marks a scan's Job, pod and ConfigMaps; its value is Name. The chart's deny policy
// (DenyPolicyName) selects every pod carrying it, so Build adds no policy of its own: Cilium allows
// add up and an empty egress list denies nothing, while a deny overrides any allow.
const LabelKey = "maku.ogenki.io/skill-scan"

// DenyPolicyName is the chart's policy that denies a scan pod all ingress and egress.
const DenyPolicyName = "maku-skill-scan-deny"

// MaxFiles bounds an input's file count: each file is an item in the pod spec.
const MaxFiles = 256

// The annotations that carry the head a scan Job ran for in full; Name is only its digest.
const (
	AnnotationRepo   = "maku.ogenki.io/skill-scan-repo"
	AnnotationNumber = "maku.ogenki.io/skill-scan-number"
	AnnotationHead   = "maku.ogenki.io/skill-scan-head"
)

// ErrInputTooLarge is an input over JobSpec.MaxInputBytes or MaxFiles, or one file over ChunkBytes.
var ErrInputTooLarge = errors.New("skillscan: input too large")

// ErrInvalidPath is an input path that is not a plain relative <skill>/<path>.
var ErrInvalidPath = errors.New("skillscan: invalid input path")

// Input is a head's skill files, keyed <skill>/<path> as the pull request names them (untrusted).
type Input struct {
	Repo   string
	Number int
	Head   string
	Files  map[string][]byte
}

// JobSpec is the deployment's scan settings.
type JobSpec struct {
	Namespace, Image, ServiceAccount, RuntimeClass string
	Timeout                                        time.Duration
	MaxInputBytes                                  int64
	// Isolation names the deny policy the runner requires before any Job: config's
	// SkillScanIsolationCilium (also when empty) or SkillScanIsolationNetworkPolicy (preflight R15).
	Isolation string
}

// Objects are a scan's Job and the ConfigMaps holding its input. The caller creates the Job, then
// the ConfigMaps owned by it.
type Objects struct {
	Job        *batchv1.Job
	ConfigMaps []*corev1.ConfigMap
}

const (
	runAsUser = 65532
	ttl       = 300
	// maxSegment is the longest path segment a filesystem takes.
	maxSegment = 255
	// maxPath is the longest input path.
	maxPath = 1024
	// nameHex is Name's digest length: 128 bits, so no head is brute-forced onto another's name.
	nameHex = 32
	// minTmp is the floor of the /tmp emptyDir, which holds the input's copy (preflight R3).
	minTmp = 16 << 20
	outDir = 16 << 20
)

// wrapper copies the projected volume first: it is a symlink farm SkillSpector refuses (preflight
// R3; /skills/* skips the volume's ..data entries). Only exit 0 (clean) and 1 (score over 50) leave
// a report; it is the log's only content. A failed copy or scan exits non-zero and prints nothing.
const wrapper = `mkdir /tmp/in && cp -rL /skills/* /tmp/in/ || exit 3; ` +
	`skillspector scan /tmp/in --recursive --max-skills 4 --no-llm --format json -o /out/report.json >/dev/null 2>&1; ` +
	`rc=$?; [ "$rc" -le 1 ] || exit "$rc"; exec cat /out/report.json`

// ProbeContainer is the scan pod's init container: it runs egressProbe and the scan starts only
// once it exits 0, egress seen blocked (T4-1).
const ProbeContainer = "egress-probe"

// probeSeconds bounds the probe's wait for the deny policy to be enforced: no round starts past it,
// so it ends within about 33 s. probeResolv names the nameservers it must not reach (UDP and TCP 53),
// probePublic the public address, and probeMetadata the cloud metadata endpoint, beside the API server.
const (
	probeSeconds  = "30"
	probeResolv   = "/etc/resolv.conf:53"
	probePublic   = "1.1.1.1:443"
	probeMetadata = "169.254.169.254:80"
)

// egressProbe is the init container's program, run by the image's python3 in isolated mode with
// the stdlib only: a CNI that enforces the deny policy only seconds after the pod starts (k3s's
// NetworkPolicy, about 5 s) would give the scanner those seconds of egress. It exits 0 after two
// consecutive rounds, at least 2 s apart, in which the API server, every nameserver in resolv.conf
// (UDP DNS and TCP), probePublic and probeMetadata were all refused, unreachable or timed out (3 s
// each), and non-zero otherwise, so the Job fails and the scan posts job_failed: no scan runs before
// the deny policy is seen enforced. It proves those targets blocked, not every address (egressprobe.py).
//
//go:embed egressprobe.py
var egressProbe string

// Name is the scan's Job name for a head: DNS-1123, deterministic per (repo, number, head), and
// short enough that its ConfigMaps' "-<n>" names stay within 63 characters.
func Name(repo string, number int, head string) string {
	sum := sha256.Sum256([]byte(repo + "\x00" + strconv.Itoa(number) + "\x00" + head))
	return "skill-scan-" + hex.EncodeToString(sum[:])[:nameHex]
}

// Matches is whether job is the scan of exactly (repo, number, head), by its annotations: a caller
// checks it before reading the Job's log as that head's result.
func Matches(job *batchv1.Job, repo string, number int, head string) bool {
	if job == nil {
		return false
	}
	a := job.Annotations
	return a[AnnotationRepo] == repo && a[AnnotationNumber] == strconv.Itoa(number) && a[AnnotationHead] == head &&
		a[AnnotationHead] != ""
}

// Build returns a head's scan Job and its input ConfigMaps: files sorted by path, packed into
// ConfigMaps of at most ChunkBytes under keys f0000…, projected read-only at /skills with their
// layout restored. The pod mounts no token, carries no credential and runs non-root on a read-only
// root with no capability; the scan starts after ProbeContainer has seen egress blocked.
func Build(in Input, spec JobSpec) (Objects, error) {
	if spec.Timeout < time.Second {
		return Objects{}, fmt.Errorf("skillscan: timeout %s under a second", spec.Timeout)
	}
	if len(in.Files) > MaxFiles {
		return Objects{}, fmt.Errorf("%w: over %d files", ErrInputTooLarge, MaxFiles)
	}
	paths, err := checkPaths(in.Files)
	if err != nil {
		return Objects{}, err
	}
	name := Name(in.Repo, in.Number, in.Head)
	labels := func() map[string]string { return map[string]string{LabelKey: name} }
	annotations := func() map[string]string {
		return map[string]string{AnnotationRepo: in.Repo, AnnotationNumber: strconv.Itoa(in.Number), AnnotationHead: in.Head}
	}

	var (
		cms     []*corev1.ConfigMap
		sources []corev1.VolumeProjection
		total   int64
		used    int
	)
	for i, p := range paths {
		b := in.Files[p]
		total += int64(len(b))
		if len(b) > ChunkBytes || total > spec.MaxInputBytes {
			return Objects{}, fmt.Errorf("%w: over %d bytes", ErrInputTooLarge, spec.MaxInputBytes)
		}
		if len(cms) == 0 || used+len(b) > ChunkBytes {
			cms = append(cms, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
				Name: fmt.Sprintf("%s-%d", name, len(cms)), Namespace: spec.Namespace, Labels: labels()}})
			sources = append(sources, corev1.VolumeProjection{ConfigMap: &corev1.ConfigMapProjection{
				LocalObjectReference: corev1.LocalObjectReference{Name: cms[len(cms)-1].Name}}})
			used = 0
		}
		used += len(b)
		cm, src := cms[len(cms)-1], sources[len(sources)-1].ConfigMap
		key := fmt.Sprintf("f%04d", i)
		if utf8.Valid(b) {
			if cm.Data == nil {
				cm.Data = map[string]string{}
			}
			cm.Data[key] = string(b)
		} else {
			if cm.BinaryData == nil {
				cm.BinaryData = map[string][]byte{}
			}
			cm.BinaryData[key] = b
		}
		src.Items = append(src.Items, corev1.KeyToPath{Key: key, Path: p})
	}

	tmp := max(2*spec.MaxInputBytes, minTmp)
	hardened := func() *corev1.SecurityContext {
		return &corev1.SecurityContext{
			RunAsNonRoot:             ptrTo(true),
			RunAsUser:                ptrTo(int64(runAsUser)),
			ReadOnlyRootFilesystem:   ptrTo(true),
			AllowPrivilegeEscalation: ptrTo(false),
			Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
		}
	}
	pod := corev1.PodSpec{
		ServiceAccountName:           spec.ServiceAccount,
		AutomountServiceAccountToken: ptrTo(false),
		EnableServiceLinks:           ptrTo(false),
		RestartPolicy:                corev1.RestartPolicyNever,
		InitContainers: []corev1.Container{{
			Name:            ProbeContainer,
			Image:           spec.Image,
			Command:         []string{"python3", "-I", "-c", egressProbe},
			Args:            []string{probeSeconds, probeResolv, probePublic, probeMetadata},
			SecurityContext: hardened(),
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("32Mi")},
				Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("64Mi")},
			},
		}},
		Containers: []corev1.Container{{
			Name:            "skillspector",
			Image:           spec.Image,
			Command:         []string{"/bin/sh", "-c"},
			Args:            []string{wrapper},
			SecurityContext: hardened(),
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("250m"), corev1.ResourceMemory: resource.MustParse("256Mi")},
				Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("512Mi")},
			},
			VolumeMounts: []corev1.VolumeMount{
				{Name: "skills", MountPath: "/skills", ReadOnly: true},
				{Name: "out", MountPath: "/out"},
				{Name: "tmp", MountPath: "/tmp"},
			},
		}},
		Volumes: []corev1.Volume{
			{Name: "skills", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: sources, DefaultMode: ptrTo(int32(0o444))}}},
			{Name: "out", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{
				SizeLimit: resource.NewQuantity(outDir, resource.BinarySI)}}},
			{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{
				SizeLimit: resource.NewQuantity(tmp, resource.BinarySI)}}},
		},
	}
	if spec.RuntimeClass != "" {
		pod.RuntimeClassName = ptrTo(spec.RuntimeClass)
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: spec.Namespace, Labels: labels(), Annotations: annotations()},
		Spec: batchv1.JobSpec{
			BackoffLimit:            ptrTo(int32(0)),
			ActiveDeadlineSeconds:   ptrTo(int64(spec.Timeout.Seconds())),
			TTLSecondsAfterFinished: ptrTo(int32(ttl)),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels(), Annotations: annotations()},
				Spec:       pod,
			},
		},
	}
	return Objects{Job: job, ConfigMaps: cms}, nil
}

// checkPaths returns the input's paths sorted, or ErrInvalidPath for one that is not
// <skill>/<path> of plain segments: no absolute path, no "." or "..", no empty segment, no
// backslash or control byte, nothing over maxPath bytes, no skill directory the wrapper's /skills/* glob would skip, and no
// file that is also another file's directory.
func checkPaths(files map[string][]byte) ([]string, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: no file", ErrInvalidPath)
	}
	paths := make([]string, 0, len(files))
	dirs := map[string]bool{}
	for p := range files {
		segs := strings.Split(p, "/")
		if len(segs) < 2 || len(p) > maxPath || !utf8.ValidString(p) || strings.HasPrefix(segs[0], ".") {
			return nil, fmt.Errorf("%w: %q", ErrInvalidPath, p)
		}
		for _, s := range segs {
			if s == "" || s == "." || s == ".." || len(s) > maxSegment || strings.ContainsFunc(s, badRune) {
				return nil, fmt.Errorf("%w: %q", ErrInvalidPath, p)
			}
		}
		for i := 1; i < len(segs); i++ {
			dirs[strings.Join(segs[:i], "/")] = true
		}
		paths = append(paths, p)
	}
	for _, p := range paths {
		if dirs[p] {
			return nil, fmt.Errorf("%w: %q is a file and a directory", ErrInvalidPath, p)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func badRune(r rune) bool { return r == '\\' || r < 0x20 || r == 0x7f }

func ptrTo[T any](v T) *T { return &v }
