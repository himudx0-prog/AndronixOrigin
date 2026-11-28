package conf

import "testing"

// BenchmarkLoadAll reads every distro, desktop and dev pack, as the
// install menu and `andronix list` do.
func BenchmarkLoadAll(b *testing.B) {
	b.Setenv("ANDRONIX_DATA", "")
	for b.Loop() {
		for _, id := range DistroIDs() {
			if _, err := LoadDistro(id); err != nil {
				b.Fatal(err)
			}
		}
		for _, id := range DesktopIDs() {
			if _, err := ResolveDesktop(id); err != nil {
				b.Fatal(err)
			}
		}
		for _, id := range PackIDs() {
			if _, err := LoadPack(id); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkResolveDistro maps ids, aliases and the app's keys to distros.
func BenchmarkResolveDistro(b *testing.B) {
	b.Setenv("ANDRONIX_DATA", "")
	keys := []string{"debian", "Ubuntu22", "Ubuntu20", "noble", "Kali", "Fedora", "arch", "void"}
	for b.Loop() {
		for _, k := range keys {
			if _, err := ResolveDistro(k); err != nil {
				b.Fatal(err)
			}
		}
	}
}
