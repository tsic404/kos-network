// Command kos-network-pack writes the kos-network extension package, built by
// network.Artifact(), and its digest sidecar (KOSD-C-17, SDK-C-4).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/tsic404/kos-network/pkg/network"
)

func main() {
	out := flag.String("out", filepath.Join("dist", "kos-network.tar"), "package archive to write")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(out string) error {
	pkg, archive, err := network.Artifact()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(out, archive, 0o644); err != nil {
		return fmt.Errorf("write package: %w", err)
	}
	if err := os.WriteFile(out+".digest", []byte(pkg.Digest.String()+"\n"), 0o644); err != nil {
		return fmt.Errorf("write digest: %w", err)
	}
	fmt.Println(pkg.Digest)
	return nil
}
