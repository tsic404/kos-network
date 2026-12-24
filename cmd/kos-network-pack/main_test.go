package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsic404/kos-sdk/packaging"

	"github.com/tsic404/kos-network/pkg/network"
)

// TestRun__writesTheArtifactAndDigestBesideTheOutput checks the pack entry
// writes exactly the bytes network.Artifact() returns, leaves them intact, and
// writes the digest sidecar beside the archive (KOSD-C-17, SDK-C-4).
func TestRun__writesTheArtifactAndDigestBesideTheOutput(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "dist", "kos-network.tar")

	if err := run(out); err != nil {
		t.Fatalf("run: %v", err)
	}
	archive, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read package archive: %v", err)
	}
	pkg, wantArchive, err := network.Artifact()
	if err != nil {
		t.Fatalf("pack the artifact: %v", err)
	}
	if !bytes.Equal(archive, wantArchive) {
		t.Fatal("the written archive is not the artifact bytes")
	}
	digestText, err := os.ReadFile(out + ".digest")
	if err != nil {
		t.Fatalf("read default digest file: %v", err)
	}
	if string(digestText) != pkg.Digest.String()+"\n" {
		t.Fatalf("digest file = %q, want %q", digestText, pkg.Digest.String()+"\n")
	}
	if _, err := packaging.Verify(archive, pkg.Digest); err != nil {
		t.Fatalf("verify the written package: %v", err)
	}
}

// TestRun__packageWriteFailureIsReported keeps a failed archive write from
// reporting success.
func TestRun__packageWriteFailureIsReported(t *testing.T) {
	out := t.TempDir()
	err := run(out)
	if err == nil {
		t.Fatal("run wrote a package over an existing directory")
	}
	if !strings.Contains(err.Error(), "write package") {
		t.Fatalf("error = %q, want it to name the package write", err)
	}
}

// TestRun__digestWriteFailureIsReported keeps a failed digest write from
// leaving a package that cannot be verified.
func TestRun__digestWriteFailureIsReported(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "dist", "kos-network.tar")
	if err := os.MkdirAll(out+".digest", 0o755); err != nil {
		t.Fatalf("occupy the digest path: %v", err)
	}
	err := run(out)
	if err == nil {
		t.Fatal("run wrote the digest over an existing directory")
	}
	if !strings.Contains(err.Error(), "write digest") {
		t.Fatalf("error = %q, want it to name the digest write", err)
	}
}
