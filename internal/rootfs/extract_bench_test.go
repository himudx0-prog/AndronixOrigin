package rootfs

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// benchWords makes file contents compress like the text and ELF data of a
// real rootfs (neither all zeros nor random).
var benchWords = strings.Fields(`usr lib share doc bin sbin etc var
	libc so 6 x86_64 linux gnu debian copyright changelog gz python3 dist
	packages init d systemd locale en_US UTF-8 man1 man5 man8 include
	ELF GLIBC_2 17 GLIBC_2 34 _start main __libc_start_main printf malloc`)

type benchEntry struct {
	name, link string
	typ        byte
	data       []byte
}

// benchTree is a small usr-merged rootfs: directories, regular files,
// relative and absolute symlinks, hard links, and paths written through
// the top-level symlinks (bin/, lib/) the way distro images do.
func benchTree(files int) []benchEntry {
	r := rand.New(rand.NewPCG(1, 2))
	content := func(n int) []byte {
		var b bytes.Buffer
		for b.Len() < n {
			if r.IntN(8) == 0 {
				for range 16 {
					b.WriteByte(byte(r.Uint32()))
				}
			} else {
				b.WriteString(benchWords[r.IntN(len(benchWords))])
				b.WriteByte(' ')
			}
		}
		return b.Bytes()[:n]
	}
	es := []benchEntry{
		{name: "usr/", typ: tar.TypeDir},
		{name: "usr/bin/", typ: tar.TypeDir},
		{name: "usr/lib/", typ: tar.TypeDir},
		{name: "usr/share/", typ: tar.TypeDir},
		{name: "usr/share/doc/", typ: tar.TypeDir},
		{name: "etc/", typ: tar.TypeDir},
		{name: "etc/alternatives/", typ: tar.TypeDir},
		{name: "bin", typ: tar.TypeSymlink, link: "usr/bin"},
		{name: "lib", typ: tar.TypeSymlink, link: "usr/lib"},
	}
	for i := range files {
		pkg := fmt.Sprintf("pkg%03d", i/10)
		switch i % 10 {
		case 0:
			es = append(es,
				benchEntry{name: "usr/share/doc/" + pkg + "/", typ: tar.TypeDir},
				benchEntry{name: "lib/" + pkg + "/", typ: tar.TypeDir})
			fallthrough
		case 1, 2, 3:
			es = append(es, benchEntry{name: fmt.Sprintf("usr/share/doc/%s/file%d", pkg, i), typ: tar.TypeReg, data: content(256 + r.IntN(2048))})
		case 4, 5:
			es = append(es, benchEntry{name: fmt.Sprintf("lib/%s/lib%d.so.1", pkg, i), typ: tar.TypeReg, data: content(2048 + r.IntN(12288))})
		case 6:
			es = append(es, benchEntry{name: fmt.Sprintf("bin/tool%d", i), typ: tar.TypeReg, data: content(4096 + r.IntN(8192))})
		case 7:
			es = append(es, benchEntry{name: fmt.Sprintf("usr/lib/%s/lib%d.so", pkg, i), typ: tar.TypeSymlink, link: fmt.Sprintf("lib%d.so.1", i-2)})
		case 8:
			es = append(es, benchEntry{name: fmt.Sprintf("etc/alternatives/alt%d", i), typ: tar.TypeSymlink, link: fmt.Sprintf("/usr/bin/tool%d", i-2)})
		case 9:
			es = append(es, benchEntry{name: fmt.Sprintf("usr/bin/link%d", i), typ: tar.TypeLink, link: fmt.Sprintf("usr/bin/tool%d", i-3)})
		}
	}
	return es
}

func benchTar(b testing.TB, es []benchEntry) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	mt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, e := range es {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Linkname: e.link, ModTime: mt, Mode: 0o644}
		switch e.typ {
		case tar.TypeDir:
			h.Mode = 0o755
		case tar.TypeReg:
			h.Size = int64(len(e.data))
		}
		if err := tw.WriteHeader(h); err != nil {
			b.Fatal(err)
		}
		if _, err := tw.Write(e.data); err != nil {
			b.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		b.Fatal(err)
	}
	return buf.Bytes()
}

func benchCompress(b testing.TB, codec string, raw []byte) []byte {
	var buf bytes.Buffer
	var w io.WriteCloser
	var err error
	switch codec {
	case "tar":
		return raw
	case "gzip":
		w = gzip.NewWriter(&buf)
	case "xz":
		w, err = xz.NewWriter(&buf)
	case "zstd":
		w, err = zstd.NewWriter(&buf)
	}
	if err != nil {
		b.Fatal(err)
	}
	if _, err := w.Write(raw); err != nil {
		b.Fatal(err)
	}
	if err := w.Close(); err != nil {
		b.Fatal(err)
	}
	return buf.Bytes()
}

func writeArchive(b *testing.B, dir, name string, data []byte) string {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		b.Fatal(err)
	}
	return p
}

// BenchmarkExtract unpacks a ~1000-file rootfs (about 4 MB) in each
// archive format the installer accepts.
func BenchmarkExtract(b *testing.B) {
	raw := benchTar(b, benchTree(1000))
	for _, codec := range []string{"tar", "gzip", "xz", "zstd"} {
		b.Run(codec, func(b *testing.B) {
			tmp := b.TempDir()
			archive := writeArchive(b, tmp, "rootfs."+codec, benchCompress(b, codec, raw))
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				b.StopTimer()
				root, err := os.MkdirTemp(tmp, "root")
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				x := &Extractor{Root: root, Progress: func(cur, total int64) {}}
				if err := x.ExtractFile(archive); err != nil {
					b.Fatal(err)
				}
				x.Finish()
				b.StopTimer()
				if len(x.Warnings) > 0 {
					b.Fatalf("warnings: %v", x.Warnings[:min(5, len(x.Warnings))])
				}
				if err := Remove(root); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}

// BenchmarkExtractLayers unpacks a two-layer OCI image: the upper layer
// replaces files and removes others with whiteouts.
func BenchmarkExtractLayers(b *testing.B) {
	lower := benchTree(1000)
	var upper []benchEntry
	for i, e := range lower {
		switch {
		case e.typ == tar.TypeReg && i%5 == 0:
			upper = append(upper, benchEntry{name: e.name, typ: tar.TypeReg, data: bytes.ToUpper(e.data)})
		case e.typ == tar.TypeReg && i%7 == 0:
			dir, base := filepath.Split(e.name)
			upper = append(upper, benchEntry{name: dir + ".wh." + base, typ: tar.TypeReg})
		}
	}
	tmp := b.TempDir()
	l1 := writeArchive(b, tmp, "layer1.tar.gz", benchCompress(b, "gzip", benchTar(b, lower)))
	l2 := writeArchive(b, tmp, "layer2.tar.gz", benchCompress(b, "gzip", benchTar(b, upper)))
	for b.Loop() {
		b.StopTimer()
		root, err := os.MkdirTemp(tmp, "root")
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		x := &Extractor{Root: root, Layers: true}
		for _, l := range []string{l1, l2} {
			if err := x.ExtractFile(l); err != nil {
				b.Fatal(err)
			}
		}
		x.Finish()
		b.StopTimer()
		if err := Remove(root); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}

// BenchmarkResolve maps archive paths to host paths through the rootfs's
// relative, absolute and chained symlinks.
func BenchmarkResolve(b *testing.B) {
	root := b.TempDir()
	for _, d := range []string{"usr/bin", "usr/lib/x86_64-linux-gnu", "etc/alternatives"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			b.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"bin":                              "usr/bin",
		"lib":                              "usr/lib",
		"lib64":                            "/usr/lib/x86_64-linux-gnu",
		"etc/alternatives/editor":          "/bin/nano",
		"usr/bin/vi":                       "/etc/alternatives/editor",
		"usr/lib/x86_64-linux-gnu/libc.so": "../../../lib/x86_64-linux-gnu/libc.so.6",
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			b.Fatal(err)
		}
	}
	names := []string{
		"usr/share/doc/bash/copyright",
		"bin/bash",
		"lib/x86_64-linux-gnu/libc.so.6",
		"lib64/ld-linux-x86-64.so.2",
		"usr/bin/vi",
		"usr/lib/x86_64-linux-gnu/libc.so",
		"usr/bin/../lib/../../../etc/passwd",
	}
	for b.Loop() {
		for _, n := range names {
			if _, err := resolveIn(root, n, true, nil); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkRepairHostLinks walks a moved rootfs and rewrites the symlinks
// that still name the old host path.
func BenchmarkRepairHostLinks(b *testing.B) {
	tmp := b.TempDir()
	root := filepath.Join(tmp, "distros", "debian", "rootfs")
	old := "/data/data/com.termux/files/home/.andronix/distros/debian/rootfs"
	var links [][2]string
	for i := range 500 {
		dir := filepath.Join(root, "usr", "lib", fmt.Sprintf("pkg%03d", i/10))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%d", i)), nil, 0o644); err != nil {
			b.Fatal(err)
		}
		target := fmt.Sprintf("%s/usr/lib/pkg%03d/file%d", old, i/10, i)
		if i%4 == 0 {
			target = fmt.Sprintf("%s/.l2s.file%d0001", old, i)
		}
		links = append(links, [2]string{filepath.Join(dir, fmt.Sprintf("link%d", i)), target})
	}
	for b.Loop() {
		b.StopTimer()
		for _, l := range links {
			os.Remove(l[0])
			if err := os.Symlink(l[1], l[0]); err != nil {
				b.Fatal(err)
			}
		}
		b.StartTimer()
		if n := RepairHostLinks(root); n != len(links) {
			b.Fatalf("repaired %d links, want %d", n, len(links))
		}
	}
}
