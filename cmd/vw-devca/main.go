// Command vw-devca generates the development CA and component certificates
// used for mTLS between VaultWatch services. Run it via `make certs`.
//
// Output (default ./.certs, which is gitignored):
//
//	ca.pem, ca-key.pem
//	<component>.pem, <component>-key.pem   for each devca.Components()
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/TuetrungNguyen/vaultwatch/internal/devca"
)

func main() {
	out := flag.String("out", ".certs", "output directory")
	force := flag.Bool("force", false, "regenerate everything, including the CA")
	flag.Parse()

	if err := run(*out, *force); err != nil {
		fmt.Fprintln(os.Stderr, "vw-devca:", err)
		os.Exit(1)
	}
}

func run(dir string, force bool) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	caCert, caKey := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem")
	now := time.Now()

	var ca *devca.CA
	if !force && exists(caCert) && exists(caKey) {
		certPEM, err := os.ReadFile(caCert) // #nosec G304 -- path is the operator-chosen output dir
		if err != nil {
			return err
		}
		keyPEM, err := os.ReadFile(caKey) // #nosec G304 -- see above
		if err != nil {
			return err
		}
		if ca, err = devca.LoadCA(certPEM, keyPEM); err != nil {
			return fmt.Errorf("existing CA in %s is unusable (rerun with -force): %w", dir, err)
		}
		fmt.Println("using existing CA", caCert)
	} else {
		var err error
		if ca, err = devca.NewCA("VaultWatch Dev CA", now); err != nil {
			return err
		}
		keyPEM, err := ca.KeyPEM()
		if err != nil {
			return err
		}
		if err := write(caCert, ca.CertPEM(), 0o644); err != nil {
			return err
		}
		if err := write(caKey, keyPEM, 0o600); err != nil {
			return err
		}
		fmt.Println("created CA", caCert)
	}

	for _, c := range devca.Components() {
		certPath := filepath.Join(dir, c.Name+".pem")
		keyPath := filepath.Join(dir, c.Name+"-key.pem")
		if !force && exists(certPath) && exists(keyPath) {
			fmt.Println("exists  ", certPath)
			continue
		}
		certPEM, keyPEM, err := ca.Issue(c.Spec, now)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		if err := write(certPath, certPEM, 0o644); err != nil {
			return err
		}
		if err := write(keyPath, keyPEM, 0o600); err != nil {
			return err
		}
		fmt.Println("issued  ", certPath)
	}
	return nil
}

// write atomically replaces path with data using the given permissions.
func write(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close() // already failing; the write error is the one to report
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() // already failing; the write error is the one to report
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
