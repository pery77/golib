package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A macOS dist build is universal: its executable and every library in its
// app hold a copy for Apple silicon and a copy for Intel processors, and
// macOS runs the one that fits the Mac, so neither needs Rosetta (see
// docs/tooling.md#dist-builds). GoLib builds the game once for each,
// which Go does from either kind of Mac, since GoLib's builds need no C
// compiler, and joins the two copies into one universal Mach-O file
// itself, as Apple's lipo does, so nothing from Xcode is needed.

// macArchs are the processors a macOS dist build runs on, in Go's names.
var macArchs = []string{"amd64", "arm64"}

// macCPUs are the Mach-O CPU types of macArchs, and the alignment, as a
// power of two, that lipo gives each one's copy in a universal file: the
// page size of the processor.
var macCPUs = map[string]struct {
	cpu   macho.Cpu
	align uint32
}{
	"amd64": {macho.CpuAmd64, 12},
	"arm64": {macho.CpuArm64, 14},
}

// machOArch returns the name GoLib gives the processor cpu is for, such as
// arm64.
func machOArch(cpu macho.Cpu) string {
	for arch, c := range macCPUs {
		if c.cpu == cpu {
			return arch
		}
	}
	return cpu.String()
}

// machOSlice is a copy of a program or a library for one processor.
type machOSlice struct {
	cpu, subCPU uint32
	data        []byte
}

// machOSlices returns the copies data holds: one for a plain Mach-O file,
// one for each processor of a universal one.
func machOSlices(data []byte) ([]machOSlice, error) {
	if len(data) >= 4 && binary.BigEndian.Uint32(data) == macho.MagicFat {
		fat, err := macho.NewFatFile(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		var found []machOSlice
		for _, a := range fat.Arches {
			end := uint64(a.Offset) + uint64(a.Size)
			if end > uint64(len(data)) {
				return nil, fmt.Errorf("its copy for %s goes past its end", machOArch(a.Cpu))
			}
			found = append(found, machOSlice{uint32(a.Cpu), a.SubCpu, data[a.Offset:end]})
		}
		return found, nil
	}
	file, err := macho.NewFile(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("not a macOS program or library: %w", err)
	}
	return []machOSlice{{uint32(file.Cpu), file.SubCpu, data}}, nil
}

// machOArchs returns the processors the Mach-O file data runs on, by GoLib's
// names, sorted.
func machOArchs(data []byte) ([]string, error) {
	found, err := machOSlices(data)
	if err != nil {
		return nil, err
	}
	var archs []string
	for _, s := range found {
		archs = append(archs, machOArch(macho.Cpu(s.cpu)))
	}
	slices.Sort(archs)
	return archs, nil
}

// universal joins Mach-O files into one universal file that holds the copy
// for each processor that they hold, Intel's first, as lipo orders them.
// Two copies for one processor are an error.
func universal(files ...[]byte) ([]byte, error) {
	var all []machOSlice
	for _, data := range files {
		found, err := machOSlices(data)
		if err != nil {
			return nil, err
		}
		for _, s := range found {
			if slices.ContainsFunc(all, func(seen machOSlice) bool { return seen.cpu == s.cpu }) {
				return nil, fmt.Errorf("two copies for %s", machOArch(macho.Cpu(s.cpu)))
			}
			all = append(all, s)
		}
	}
	slices.SortFunc(all, func(a, b machOSlice) int { return int(a.cpu) - int(b.cpu) })

	// The header, then each copy at a multiple of its alignment, with zeros
	// in between.
	be := binary.BigEndian
	out := be.AppendUint32(nil, macho.MagicFat)
	out = be.AppendUint32(out, uint32(len(all)))
	offset := uint64(8 + 20*len(all))
	type placed struct{ offset, align uint32 }
	var places []placed
	for _, s := range all {
		align := uint32(12)
		for _, c := range macCPUs {
			if uint32(c.cpu) == s.cpu {
				align = c.align
			}
		}
		step := uint64(1) << align
		offset = (offset + step - 1) / step * step
		if offset+uint64(len(s.data)) > 1<<32-1 {
			return nil, fmt.Errorf("too big for a universal file: over 4 GB")
		}
		places = append(places, placed{uint32(offset), align})
		offset += uint64(len(s.data))
	}
	for i, s := range all {
		out = be.AppendUint32(out, s.cpu)
		out = be.AppendUint32(out, s.subCPU)
		out = be.AppendUint32(out, places[i].offset)
		out = be.AppendUint32(out, uint32(len(s.data)))
		out = be.AppendUint32(out, places[i].align)
	}
	for i, s := range all {
		out = append(out, make([]byte, int(places[i].offset)-len(out))...)
		out = append(out, s.data...)
	}
	return out, nil
}

// writeUniversal joins the Mach-O files at sources into one universal file
// at target, which it replaces, with the permissions of the first.
func writeUniversal(target string, sources ...string) error {
	var files [][]byte
	for _, source := range sources {
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		files = append(files, data)
	}
	joined, err := universal(files...)
	if err != nil {
		return fmt.Errorf("cannot join %s: %w", joinWords(baseNames(sources)), err)
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(sources[0]); err == nil {
		perm = info.Mode().Perm() | 0o200
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	_ = os.Remove(target)
	return os.WriteFile(target, joined, perm)
}

// baseNames returns the last element of each path.
func baseNames(paths []string) []string {
	var names []string
	for _, p := range paths {
		names = append(names, filepath.Base(p))
	}
	return names
}

// macLibffi is where the app of a macOS dist build carries libffi, which
// raylib-go calls raylib through, and the path the ffi module loads it from
// there, which dist builds give it with -X. The ffi module would otherwise
// copy the libffi it embeds into the player's ~/Library/Caches, by a name
// without the processor in it, and keep the first copy any game put there:
// on a Mac with Apple silicon that once ran a game built for Intel, the
// copy for Intel, which a game running for Apple silicon can't load.
const (
	macLibffiName = "libffi.8.dylib"
	macLibffiPath = "@executable_path/../Frameworks/" + macLibffiName
)

// macLibffiFiles returns libffi for each of macArchs, from the ffi module
// in modules.
func macLibffiFiles(modules []goModule) ([]string, error) {
	for _, m := range modules {
		if m.Path != ffiModule {
			continue
		}
		var files []string
		for _, arch := range macArchs {
			file, found := libffiFiles["darwin/"+arch]
			if !found {
				return nil, fmt.Errorf("%s has no libffi for darwin/%s", ffiModule, arch)
			}
			files = append(files, filepath.Join(m.Dir, filepath.FromSlash(file)))
		}
		return files, nil
	}
	return nil, nil
}

// macNativeFile returns golibnative for macOS on arch processors: the one
// golib setup put in .tools/native/ for this Mac's, and for the other,
// one in .tools/native/darwin-<arch>/, downloaded from nativeRelease when
// it is missing or different, or built there by hand.
func (c *cli) macNativeFile(game, arch string) (string, error) {
	if arch == c.goarch {
		if !isFile(c.nativeFile()) {
			return "", c.errNoNative(game)
		}
		return c.nativeFile(), nil
	}
	folder := "darwin-" + arch
	file := c.path(".tools", "native", folder, c.nativeName())
	if sum, found := c.natives["darwin/"+arch]; found {
		url := fmt.Sprintf("https://github.com/%s/releases/download/%s/golibnative-darwin-%s.dylib", nativeRepository, nativeRelease, arch)
		downloaded, err := c.syncDownload(url, sum, file)
		if err != nil {
			return "", fmt.Errorf("cannot download GoLib's native library %s for darwin/%s: %w", nativeRelease, arch, err)
		}
		if downloaded {
			c.check("ok", fmt.Sprintf("GoLib's native library %s for darwin/%s downloaded into .tools/native/%s/, for the app's copy for %s", nativeRelease, arch, folder, arch))
		}
		return file, nil
	}
	if isFile(file) {
		return file, nil
	}
	return "", fmt.Errorf("%s uses rigid bodies, and %s has no GoLib native library for darwin/%s, which a universal app needs: build one into .tools/native/%s/%s (see native/README.md)", c.gameModule(game), nativeRelease, arch, folder, c.nativeName())
}

// macLLMDir returns the folder that holds golibllm for macOS on arch
// processors: .tools/llm/ for this Mac's, which golib setup fills, and for
// the other, .tools/llm-darwin-<arch>/, downloaded from llmRelease when it
// is missing or different. It is beside .tools/llm/, not in it, since
// setup empties .tools/llm/ to unpack a release.
func (c *cli) macLLMDir(arch string) (string, error) {
	if arch == c.goarch {
		return c.llmDir(), nil
	}
	platform := "darwin/" + arch
	dir := c.path(".tools", "llm-darwin-"+arch)
	sum, found := c.llms[platform]
	if !found {
		if isFile(filepath.Join(dir, c.llmName())) {
			return dir, nil
		}
		return "", fmt.Errorf("%s has no GoLib library for language models for %s, which a universal app needs: build one into .tools/llm-darwin-%s/ (see native/README.md)", llmRelease, platform, arch)
	}
	if err := c.fetchLLM(platform, sum, dir); err != nil {
		return "", fmt.Errorf("cannot download GoLib's library for language models %s for %s: %w", llmRelease, platform, err)
	}
	return dir, nil
}

// copyUniversalLLM puts golibllm and the libraries beside it into dir, for
// a game built at exe that loads a language model, each joined from its
// copies for macArchs, and returns what it put there. A library that only
// one processor's release has goes in as it is.
func (c *cli) copyUniversalLLM(game, exe, dir string) ([]string, error) {
	uses, err := usesLanguageModels(exe)
	if err != nil || !uses {
		return nil, err
	}
	byName := map[string][]string{}
	var names []string
	for _, arch := range macArchs {
		source, err := c.macLLMDir(arch)
		if err != nil {
			return nil, err
		}
		if !isFile(filepath.Join(source, c.llmName())) {
			return nil, fmt.Errorf("%s loads a language model, which needs GoLib's library for them, and %s has no %s: run golib setup (see native/README.md)", c.gameModule(game), c.shown(source), c.llmName())
		}
		for _, f := range c.llmFilesIn(source) {
			name := filepath.Base(f)
			if byName[name] == nil {
				names = append(names, name)
			}
			byName[name] = append(byName[name], f)
		}
	}
	slices.Sort(names)
	var copied []string
	for _, name := range names {
		target := filepath.Join(dir, name)
		if err := writeUniversal(target, byName[name]...); err != nil {
			return nil, err
		}
		copied = append(copied, target)
	}
	return copied, nil
}

// checkUniversal warns when the library at path, which a universal app
// carries, lacks a copy for one of macArchs, so that the game can't load it
// on such Macs.
func (c *cli) checkUniversal(path, what string) {
	data, err := os.ReadFile(path)
	if err != nil {
		c.check("warn", fmt.Sprintf("cannot read %s to check its processors: %v", what, err))
		return
	}
	archs, err := machOArchs(data)
	if err != nil {
		c.check("warn", fmt.Sprintf("%s: %v", what, err))
		return
	}
	var missing []string
	for _, arch := range macArchs {
		if !slices.Contains(archs, arch) {
			missing = append(missing, arch)
		}
	}
	if len(missing) > 0 {
		c.check("warn", fmt.Sprintf("%s has no copy for %s, only for %s, so the game can't load it on those Macs: use a newer one", what, strings.Join(missing, " and "), strings.Join(archs, " and ")))
	}
}
