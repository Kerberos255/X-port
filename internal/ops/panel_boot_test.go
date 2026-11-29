package ops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPanelRecoveryAcrossBootBoundaries(t *testing.T) {
	liveBoot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		t.Skipf("Linux boot ID unavailable: %v", err)
	}
	for _, scenario := range []string{"same-boot", "service-not-started", "reboot-after-swap", "reboot-after-commit", "unrelated-binary"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "xport")
			stage, err := os.MkdirTemp(dir, ".xport-stage-")
			if err != nil {
				t.Fatal(err)
			}
			writeExecutable(t, bin, "old")
			writeExecutable(t, filepath.Join(stage, "candidate.ready"), "new")
			for link, from := range map[string]string{"expected": bin, "activated-binary": filepath.Join(stage, "candidate.ready")} {
				if err := os.Link(from, filepath.Join(stage, link)); err != nil {
					t.Fatal(err)
				}
			}
			mustWrite := func(name, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(stage, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			marker := "a-different-boot"
			if scenario == "same-boot" {
				marker = string(liveBoot)
			}
			mustWrite("boot-id", marker)
			mustWrite("target-path", bin)
			mustWrite("activating", "")
			status := filepath.Join(dir, "result")
			mustWrite("result-path", status)
			mustWrite("result-operation", "fixture")
			if scenario != "service-not-started" {
				if err := os.Rename(filepath.Join(stage, "candidate.ready"), bin); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "unrelated-binary" {
				if err := os.Remove(bin); err != nil {
					t.Fatal(err)
				}
				writeExecutable(t, bin, "unrelated")
			}
			if scenario == "reboot-after-commit" {
				mustWrite("outcome", "updated")
			}
			cmd := exec.Command("/bin/sh", "-c", panelBootRecoveryScript(), "recover", bin)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("recovery failed: %v\n%s", err, out)
			}
			want, wantResult := "old", "fixture\nrolled_back\n"
			switch scenario {
			case "same-boot":
				want, wantResult = "new", ""
			case "reboot-after-commit":
				want, wantResult = "new", "fixture\nupdated\n"
			case "unrelated-binary":
				want, wantResult = "unrelated", ""
			}
			b, _ := os.ReadFile(bin)
			result, _ := os.ReadFile(status)
			if string(b) != want || string(result) != wantResult {
				t.Fatalf("binary=%q result=%q", b, result)
			}
			if wantResult != "" {
				if _, err := os.Stat(stage); !os.IsNotExist(err) {
					t.Fatalf("unprocessed stage: %v", err)
				}
			}
		})
	}
}

func TestPanelSupervisorDoesNotTreatActiveAsHTTPHealthy(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "xport")
	stage, err := os.MkdirTemp(dir, ".xport-stage-")
	if err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(stage, "candidate")
	writeExecutable(t, bin, "#!/bin/sh\necho 0.3.2\n")
	writeExecutable(t, candidate+".ready", "#!/bin/sh\necho 0.3.3\n")
	if err := os.Link(bin, filepath.Join(stage, "expected")); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(dir, "sleep"), "#!/bin/sh\nexit 0\n")
	writeExecutable(t, filepath.Join(dir, "systemctl"), "#!/bin/sh\nexit 0\n")
	writeExecutable(t, filepath.Join(dir, "curl"), "#!/bin/sh\nif [ \"$(\"$TEST_PANEL\" version)\" = 0.3.2 ]; then echo '{\"version\":\"0.3.2\"}'; else exit 22; fi\n")
	status := filepath.Join(dir, "result")
	cmd := exec.Command("/bin/sh", "-c", verifiedBinaryRestartScript(), "activation", "xport.service", bin, bin+".previous", status, "fixture", candidate, "http://127.0.0.1:1/api/xport/version")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_PANEL="+bin)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("supervisor: %v\n%s", err, out)
	}
	result, err := os.ReadFile(status)
	if err != nil || strings.TrimSpace(string(result)) != "fixture\nrolled_back" {
		t.Fatalf("bad result %q %v", result, err)
	}
}
