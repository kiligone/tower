// Package webauth holds the single-user credential, session and TLS material
// for the tower web console.
//
// The console is reachable from the LAN, so it needs its own authentication:
// the daemon's loopback guarantee does not apply here. The account defaults to
// admin/password and is persisted 0600 in the data directory, so an operator
// can change it without rebuilding the binary.
package webauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// CredentialsFile is the console credential file inside the data directory.
const CredentialsFile = "web-auth.json"

// First-start credentials. They are written to CredentialsFile so an operator
// can see and change them without rebuilding.
const (
	DefaultUsername = "admin"
	DefaultPassword = "password"
)

// Environment overrides, applied before the credential file. Useful for
// containers and for keeping the password out of a unit file.
const (
	EnvUsername = "TOWER_WEB_USER"
	EnvPassword = "TOWER_WEB_PASSWORD"
)

// Credentials is the single console account.
type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// UsesDefaultPassword reports whether the shipped password is still in place.
func (c Credentials) UsesDefaultPassword() bool {
	return c.Password == DefaultPassword
}

// LoadCredentials returns the console account, creating the default file on
// first use.
//
// The environment wins over the file so a deployment can inject a real password
// without ever writing it to disk.
func LoadCredentials(dir string) (Credentials, error) {
	if user, pass := os.Getenv(EnvUsername), os.Getenv(EnvPassword); user != "" && pass != "" {
		return Credentials{Username: user, Password: pass}, nil
	}

	path := filepath.Join(dir, CredentialsFile)
	if data, err := os.ReadFile(path); err == nil {
		var creds Credentials
		if json.Unmarshal(data, &creds) == nil && creds.Username != "" && creds.Password != "" {
			return creds, nil
		}
		// A malformed file is replaced rather than trusted: silently accepting an
		// empty password would leave the console wide open without warning.
	}

	creds := Credentials{Username: DefaultUsername, Password: DefaultPassword}
	blob, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return creds, fmt.Errorf("encode %s: %w", path, err)
	}
	if err := writePrivateFile(path, append(blob, '\n')); err != nil {
		return creds, err
	}
	return creds, nil
}

// Verify compares both fields in constant time.
//
// The two results are combined with a bitwise AND rather than &&, so a wrong
// username and a wrong password are indistinguishable to a timing observer.
func Verify(stored Credentials, username, password string) bool {
	if stored.Username == "" || stored.Password == "" || username == "" || password == "" {
		return false
	}
	wantUser := sha256.Sum256([]byte(stored.Username))
	gotUser := sha256.Sum256([]byte(username))
	wantPass := sha256.Sum256([]byte(stored.Password))
	gotPass := sha256.Sum256([]byte(password))
	userOK := subtle.ConstantTimeCompare(wantUser[:], gotUser[:])
	passOK := subtle.ConstantTimeCompare(wantPass[:], gotPass[:])
	return userOK&passOK == 1
}

// writePrivateFile writes data atomically with 0600 permissions.
func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".webauth-*")
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer os.Remove(file.Name())
	defer file.Close()

	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("protect %s: %w", path, err)
	}
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("install %s: %w", path, err)
	}
	return nil
}
