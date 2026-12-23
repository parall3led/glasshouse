package ledger

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// signedBytes is the message as JSON with Hash and Sig blank. It includes Seq and
// Prev, so a signature cannot be replayed elsewhere in the ledger, and a signed
// message also vouches for the whole history before it.
func (m Message) signedBytes() []byte {
	m.Hash, m.Sig = "", ""
	b, _ := json.Marshal(m)
	return b
}

func (m *Message) sign(key ed25519.PrivateKey) error {
	if m.Role != Human {
		return errors.New("only human messages are signed")
	}
	if m.RelayedBy != "" {
		return errors.New("a relayed message cannot be signed: an agent must not hold the human's key")
	}
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("bad private key")
	}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(key, m.signedBytes()))
	return nil
}

// Proven reports whether m carries a valid signature by the holder of pub.
func (m Message) Proven(pub ed25519.PublicKey) bool {
	sig, err := base64.StdEncoding.DecodeString(m.Sig)
	return err == nil && m.Role == Human && m.RelayedBy == "" &&
		len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, m.signedBytes(), sig)
}

// VerifyHuman lists the messages with role human that pub does not prove a human
// wrote. Relayed messages are always listed. A board has one human key.
func VerifyHuman(msgs []Message, pub ed25519.PublicKey) []Problem {
	var out []Problem
	for i, m := range msgs {
		if m.Role != Human || m.Proven(pub) {
			continue
		}
		why := "claims to be from a human but is not signed"
		if m.RelayedBy != "" {
			why = fmt.Sprintf("is a human's words as typed by %s, not proof of what the human said", m.RelayedBy)
		} else if m.Sig != "" {
			why = "carries a signature that does not match the human's key"
		}
		out = append(out, Problem{i + 1, why})
	}
	return out
}

// GenerateKey writes a new private key to privPath and its public half to
// pubPath. It never overwrites a file, and refuses to put the private key inside
// a git repository.
func GenerateKey(privPath, pubPath string) error {
	if repo, err := enclosingRepo(privPath); err != nil {
		return err
	} else if repo != "" {
		return fmt.Errorf("the private key must live outside any repository, but %s is inside %s", privPath, repo)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	pk, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	pb, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return err
	}
	if err := writeNew(pubPath, 0o644, &pem.Block{Type: "PUBLIC KEY", Bytes: pb}); err != nil {
		return err
	}
	if err := writeNew(privPath, 0o600, &pem.Block{Type: "PRIVATE KEY", Bytes: pk}); err != nil {
		os.Remove(pubPath) // ours: writeNew just created it
		return err
	}
	return nil
}

func writeNew(path string, mode os.FileMode, b *pem.Block) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	return errors.Join(pem.Encode(f, b), f.Close())
}

func enclosingRepo(path string) (string, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", nil
		}
		dir = up
	}
}

func readPEM(path, typ string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p, _ := pem.Decode(b)
	if p == nil || p.Type != typ {
		return nil, fmt.Errorf("%s does not hold a %s", path, typ)
	}
	return p.Bytes, nil
}

// LoadPrivateKey reads a key written by GenerateKey.
func LoadPrivateKey(path string) (ed25519.PrivateKey, error) {
	b, err := readPEM(path, "PRIVATE KEY")
	if err != nil {
		return nil, err
	}
	k, err := x509.ParsePKCS8PrivateKey(b)
	if err != nil {
		return nil, err
	}
	if ek, ok := k.(ed25519.PrivateKey); ok {
		return ek, nil
	}
	return nil, fmt.Errorf("%s is not an ed25519 key", path)
}

// LoadPublicKey reads a public key written by GenerateKey.
func LoadPublicKey(path string) (ed25519.PublicKey, error) {
	b, err := readPEM(path, "PUBLIC KEY")
	if err != nil {
		return nil, err
	}
	k, err := x509.ParsePKIXPublicKey(b)
	if err != nil {
		return nil, err
	}
	if ek, ok := k.(ed25519.PublicKey); ok {
		return ek, nil
	}
	return nil, fmt.Errorf("%s is not an ed25519 key", path)
}
