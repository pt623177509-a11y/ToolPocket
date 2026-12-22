package ignite

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// writeClasspathJar writes a manifest-only JAR whose Class-Path attribute lists
// every entry in cp. On Windows, passing a long Maven classpath directly via
// `-cp` exceeds CreateProcess's 32,767-character command line limit.
func writeClasspathJar(jarPath, cp string) error {
	entries := filepath.SplitList(cp)
	uris := make([]string, 0, len(entries))
	for _, raw := range entries {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err == nil {
			p = abs
		}
		isDir := false
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			isDir = true
		}
		uris = append(uris, pathToManifestURI(p, isDir))
	}

	manifest := buildClasspathManifest(uris)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("META-INF/MANIFEST.MF")
	if err != nil {
		return err
	}
	if _, err := w.Write(manifest); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(jarPath, buf.Bytes(), 0o600)
}

func pathToManifestURI(p string, isDir bool) string {
	slashed := filepath.ToSlash(p)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	if isDir && !strings.HasSuffix(slashed, "/") {
		slashed += "/"
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

// buildClasspathManifest formats META-INF/MANIFEST.MF with 72-byte line wrapping
// (70 bytes of content + "\r\n") as required by the JAR Manifest specification.
func buildClasspathManifest(uris []string) []byte {
	var b bytes.Buffer
	b.WriteString("Manifest-Version: 1.0\r\n")
	if len(uris) > 0 {
		line := "Class-Path: " + strings.Join(uris, " ")
		const maxLineBytes = 70
		if len(line) <= maxLineBytes {
			b.WriteString(line)
			b.WriteString("\r\n")
		} else {
			b.WriteString(line[:maxLineBytes])
			b.WriteString("\r\n")
			rest := line[maxLineBytes:]
			for len(rest) > 0 {
				n := maxLineBytes - 1 // leading space occupies 1 byte
				if len(rest) < n {
					n = len(rest)
				}
				b.WriteByte(' ')
				b.WriteString(rest[:n])
				b.WriteString("\r\n")
				rest = rest[n:]
			}
		}
	}
	b.WriteString("\r\n")
	return b.Bytes()
}
