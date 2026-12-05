package main

// An APK in plain Go, with neither the Android SDK's build tools nor a JDK:
// a binary AndroidManifest.xml for a NativeActivity, zipped with the game's
// libmain.so, and signed with APK Signature Scheme v2. The formats are
// Android's documented ones; stage 0 of the Android build tried this on a
// phone (see docs/roadmap.md#android-planned-2026-12-05).

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/crc32"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf16"
)

// apkManifest is what an APK's manifest says.
type apkManifest struct {
	id          string // the application ID, such as org.golib.asteroids
	label       string // the app's name under its icon
	versionName string // as players see it, such as 1.2.0
	versionCode uint32 // what Android compares, larger for newer
	debuggable  bool
	icon        bool // the APK carries an icon, drawable/icon in its resources
}

// The Android versions an APK asks for. 24 is Android 7.0, the oldest whose
// NDK target raylib-go builds for here; 36 is Android 16, which Google Play
// asks new apps and updates to target since 31 August 2026.
const (
	apkMinSDK    = 24
	apkTargetSDK = 36
)

// manifestElement is one element of a manifest, before encoding.
type manifestElement struct {
	name     string
	attrs    []manifestAttr
	children []*manifestElement
}

// manifestAttr is one attribute: in the android namespace unless plain, such
// as the manifest's package.
type manifestAttr struct {
	plain bool
	name  string
	kind  uint8
	text  string
	value uint32
}

// The kinds of values a binary manifest holds (Res_value in Android's
// ResourceTypes.h).
const (
	valueReference = 0x01
	valueString    = 0x03
	valueInt       = 0x10
	valueHex       = 0x11
	valueBool      = 0x12
)

// androidAttrIDs are the resource IDs of the android: attributes the manifest
// uses (android.R.attr), which Android reads attributes by.
var androidAttrIDs = map[string]uint32{
	"label":             0x01010001,
	"icon":              0x01010002,
	"name":              0x01010003,
	"hasCode":           0x0101000c,
	"debuggable":        0x0101000f,
	"exported":          0x01010010,
	"launchMode":        0x0101001d,
	"configChanges":     0x0101001f,
	"value":             0x01010024,
	"minSdkVersion":     0x0101020c,
	"versionCode":       0x0101021b,
	"versionName":       0x0101021c,
	"targetSdkVersion":  0x01010270,
	"glEsVersion":       0x01010281,
	"required":          0x0101028e,
	"extractNativeLibs": 0x010104ea,
}

func textAttr(name, text string) manifestAttr {
	return manifestAttr{name: name, kind: valueString, text: text}
}

func intAttr(name string, value uint32) manifestAttr {
	return manifestAttr{name: name, kind: valueInt, value: value}
}

func hexAttr(name string, value uint32) manifestAttr {
	return manifestAttr{name: name, kind: valueHex, value: value}
}

func boolAttr(name string, value bool) manifestAttr {
	a := manifestAttr{name: name, kind: valueBool}
	if value {
		a.value = 0xffffffff
	}
	return a
}

// element returns the manifest as elements: a NativeActivity that loads
// libmain.so, started from the launcher, with no Java code and OpenGL ES 3
// required. Android would otherwise end the activity and start another for
// a turned phone, a keyboard plugged in, the dark theme or another language,
// and a second activity would start the game's main again in the same
// process: the manifest says the game handles every configuration change
// itself, and that the activity is one, singleTask, which the launcher
// brings back however it was started.
func (m apkManifest) element() *manifestElement {
	const configChanges = 0x0001 | 0x0002 | 0x0004 | 0x0008 | 0x0010 | 0x0020 | 0x0040 | 0x0080 | 0x0100 | 0x0200 | 0x0400 | 0x0800 | 0x1000 | 0x2000 | 0x4000 | 0x40000000 // mcc to colorMode, and fontScale
	const singleTask = 2
	activity := &manifestElement{name: "activity", attrs: []manifestAttr{
		textAttr("name", "android.app.NativeActivity"),
		boolAttr("exported", true),
		intAttr("launchMode", singleTask),
		hexAttr("configChanges", configChanges),
	}, children: []*manifestElement{
		{name: "meta-data", attrs: []manifestAttr{textAttr("name", "android.app.lib_name"), textAttr("value", "main")}},
		{name: "intent-filter", children: []*manifestElement{
			{name: "action", attrs: []manifestAttr{textAttr("name", "android.intent.action.MAIN")}},
			{name: "category", attrs: []manifestAttr{textAttr("name", "android.intent.category.LAUNCHER")}},
		}},
	}}
	application := []manifestAttr{
		textAttr("label", m.label),
		boolAttr("hasCode", false),
		// Android copies the library out of the APK, so it can go in
		// compressed and needs no alignment inside the zip.
		boolAttr("extractNativeLibs", true),
	}
	if m.debuggable {
		// Left out of a release, rather than false, so nothing in it says
		// debuggable.
		application = append(application, boolAttr("debuggable", true))
	}
	if m.icon {
		application = append(application, manifestAttr{name: "icon", kind: valueReference, value: apkIconID})
	}
	return &manifestElement{name: "manifest", attrs: []manifestAttr{
		{plain: true, name: "package", kind: valueString, text: m.id},
		intAttr("versionCode", m.versionCode),
		textAttr("versionName", m.versionName),
	}, children: []*manifestElement{
		{name: "uses-sdk", attrs: []manifestAttr{intAttr("minSdkVersion", apkMinSDK), intAttr("targetSdkVersion", apkTargetSDK)}},
		{name: "uses-feature", attrs: []manifestAttr{hexAttr("glEsVersion", 0x00030000), boolAttr("required", true)}},
		{name: "application", attrs: application, children: []*manifestElement{activity}},
	}}
}

// encodeManifest writes a manifest in Android's binary XML: a string pool in
// UTF-16, the resource IDs of the android: attributes, and the elements, each
// with its attributes sorted by resource ID, as aapt writes them.
func encodeManifest(root *manifestElement) ([]byte, error) {
	const namespace = "http://schemas.android.com/apk/res/android"
	strs := []string{}
	index := map[string]uint32{}
	add := func(s string) {
		if _, found := index[s]; !found {
			index[s] = uint32(len(strs))
			strs = append(strs, s)
		}
	}
	// The android: attribute names come first, in the order of the resource
	// map, which pairs string i with resource ID i.
	var withID []string
	var walk func(e *manifestElement) error
	walk = func(e *manifestElement) error {
		for _, a := range e.attrs {
			if a.plain || slices.Contains(withID, a.name) {
				continue
			}
			if _, found := androidAttrIDs[a.name]; !found {
				return fmt.Errorf("no resource ID for android:%s", a.name)
			}
			withID = append(withID, a.name)
		}
		for _, child := range e.children {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root); err != nil {
		return nil, err
	}
	slices.SortFunc(withID, func(a, b string) int { return int(androidAttrIDs[a]) - int(androidAttrIDs[b]) })
	for _, name := range withID {
		add(name)
	}
	add("android")
	add(namespace)
	var collect func(e *manifestElement)
	collect = func(e *manifestElement) {
		add(e.name)
		for _, a := range e.attrs {
			add(a.name)
			if a.kind == valueString {
				add(a.text)
			}
		}
		for _, child := range e.children {
			collect(child)
		}
	}
	collect(root)

	var body bytes.Buffer
	le16 := func(w *bytes.Buffer, v uint16) { _ = binary.Write(w, binary.LittleEndian, v) }
	le32 := func(w *bytes.Buffer, v uint32) { _ = binary.Write(w, binary.LittleEndian, v) }
	const none = 0xffffffff

	// The resource map.
	le16(&body, 0x0180)
	le16(&body, 8)
	le32(&body, uint32(8+4*len(withID)))
	for _, name := range withID {
		le32(&body, androidAttrIDs[name])
	}
	namespaceChunk := func(kind uint16) {
		le16(&body, kind)
		le16(&body, 16)
		le32(&body, 24)
		le32(&body, 1) // line
		le32(&body, none)
		le32(&body, index["android"])
		le32(&body, index[namespace])
	}
	namespaceChunk(0x0100)
	var emit func(e *manifestElement)
	emit = func(e *manifestElement) {
		attrs := slices.Clone(e.attrs)
		// Attributes without a resource ID first, then by resource ID.
		slices.SortStableFunc(attrs, func(a, b manifestAttr) int {
			switch {
			case a.plain != b.plain && a.plain:
				return -1
			case a.plain != b.plain:
				return 1
			case a.plain:
				return 0
			}
			return int(androidAttrIDs[a.name]) - int(androidAttrIDs[b.name])
		})
		le16(&body, 0x0102)
		le16(&body, 16)
		le32(&body, uint32(36+20*len(attrs)))
		le32(&body, 1)
		le32(&body, none)
		le32(&body, none) // elements have no namespace
		le32(&body, index[e.name])
		le16(&body, 20) // where the attributes start
		le16(&body, 20) // each attribute's size
		le16(&body, uint16(len(attrs)))
		le16(&body, 0) // no id, class or style attribute
		le16(&body, 0)
		le16(&body, 0)
		for _, a := range attrs {
			if a.plain {
				le32(&body, none)
			} else {
				le32(&body, index[namespace])
			}
			le32(&body, index[a.name])
			if a.kind == valueString {
				le32(&body, index[a.text])
			} else {
				le32(&body, none)
			}
			le16(&body, 8)
			body.WriteByte(0)
			body.WriteByte(a.kind)
			if a.kind == valueString {
				le32(&body, index[a.text])
			} else {
				le32(&body, a.value)
			}
		}
		for _, child := range e.children {
			emit(child)
		}
		le16(&body, 0x0103)
		le16(&body, 16)
		le32(&body, 24)
		le32(&body, 1)
		le32(&body, none)
		le32(&body, none)
		le32(&body, index[e.name])
	}
	emit(root)
	namespaceChunk(0x0101)

	// The string pool, in UTF-16, each string after its length and ending
	// with a zero.
	var data bytes.Buffer
	offsets := make([]uint32, 0, len(strs))
	for _, s := range strs {
		offsets = append(offsets, uint32(data.Len()))
		units := utf16.Encode([]rune(s))
		if len(units) > 0x7fff {
			return nil, fmt.Errorf("%q is too long for a manifest", s)
		}
		le16(&data, uint16(len(units)))
		for _, unit := range units {
			le16(&data, unit)
		}
		le16(&data, 0)
	}
	for data.Len()%4 != 0 {
		data.WriteByte(0)
	}
	var pool bytes.Buffer
	const poolHeader = 28
	stringsStart := poolHeader + 4*len(strs)
	le16(&pool, 0x0001)
	le16(&pool, poolHeader)
	le32(&pool, uint32(stringsStart+data.Len()))
	le32(&pool, uint32(len(strs)))
	le32(&pool, 0) // no styles
	le32(&pool, 0) // UTF-16
	le32(&pool, uint32(stringsStart))
	le32(&pool, 0)
	for _, offset := range offsets {
		le32(&pool, offset)
	}
	pool.Write(data.Bytes())

	var out bytes.Buffer
	le16(&out, 0x0003)
	le16(&out, 8)
	le32(&out, uint32(8+pool.Len()+body.Len()))
	out.Write(pool.Bytes())
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// apkFile is one file of an APK, by its path in the zip. A stored file goes in
// uncompressed, its data starting at a multiple of four bytes, as Android
// asks of resources.arsc in apps that target Android 11 or later, so that it
// can map the file instead of reading it.
type apkFile struct {
	name   string
	data   []byte
	stored bool
}

// writeAPK packs files into a signed APK at path, the manifest first.
func writeAPK(path string, manifest apkManifest, files []apkFile, key *rsa.PrivateKey, cert []byte) error {
	encoded, err := encodeManifest(manifest.element())
	if err != nil {
		return err
	}
	unsigned, err := zipAPK(append([]apkFile{{name: "AndroidManifest.xml", data: encoded}}, files...))
	if err != nil {
		return err
	}
	signed, err := signAPK(unsigned, key, cert)
	if err != nil {
		return err
	}
	partial := path + ".part"
	if err := os.WriteFile(partial, signed, 0o644); err != nil {
		return err
	}
	return os.Rename(partial, path)
}

// zipAPK zips files, compressed unless stored, with a fixed date, so the same
// files make the same zip.
func zipAPK(files []apkFile) ([]byte, error) {
	modified := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range files {
		header := &zip.FileHeader{
			Name:               f.name,
			Method:             zip.Deflate,
			CRC32:              crc32.ChecksumIEEE(f.data),
			UncompressedSize64: uint64(len(f.data)),
			Modified:           modified,
		}
		data := f.data
		if f.stored {
			// The data follows a 30-byte local header, the name and the
			// extra field, which CreateRaw writes as given: an extra field
			// of zipalign's kind, 0xd935, pads it to a multiple of four.
			if err := zw.Flush(); err != nil {
				return nil, err
			}
			start := out.Len() + 30 + len(f.name) + 6
			pad := (4 - start%4) % 4
			extra := make([]byte, 6+pad)
			binary.LittleEndian.PutUint16(extra, 0xd935)
			binary.LittleEndian.PutUint16(extra[2:], uint16(2+pad))
			binary.LittleEndian.PutUint16(extra[4:], 4)
			header.Method = zip.Store
			header.Extra = extra
		} else {
			var compressed bytes.Buffer
			fw, err := flate.NewWriter(&compressed, flate.BestCompression)
			if err != nil {
				return nil, err
			}
			if _, err := fw.Write(f.data); err != nil {
				return nil, err
			}
			if err := fw.Close(); err != nil {
				return nil, err
			}
			data = compressed.Bytes()
		}
		header.CompressedSize64 = uint64(len(data))
		w, err := zw.CreateRaw(header)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// apkIconID is the resource ID of drawable/icon, the one resource GoLib's
// APKs have: package 0x7f, type 1, entry 0.
const apkIconID = 0x7f010000

// apkIconPath is where the icon goes in the APK. nodpi tells Android not to
// scale the picture for the screen's density: launchers scale it to the size
// they show icons at.
const apkIconPath = "res/drawable-nodpi-v4/icon.png"

// apkIconSize is the icon's width and height in pixels, what launchers show
// at the densest screens.
const apkIconSize = 192

// iconFiles returns the files an APK carries for its icon: the picture, and
// resources.arsc, the resource table that names it drawable/icon in package
// id, for the manifest to point at.
func iconFiles(id string, png []byte) []apkFile {
	return []apkFile{
		{name: "resources.arsc", data: encodeResourceTable(id), stored: true},
		{name: apkIconPath, data: png, stored: true},
	}
}

// encodeResourceTable writes a resource table, in Android's binary format
// (ResourceTypes.h), with one resource, drawable/icon, a file at apkIconPath
// for screens of every density.
func encodeResourceTable(id string) []byte {
	le16 := func(w *bytes.Buffer, v uint16) { _ = binary.Write(w, binary.LittleEndian, v) }
	le32 := func(w *bytes.Buffer, v uint32) { _ = binary.Write(w, binary.LittleEndian, v) }

	types := stringPoolUTF8([]string{"drawable"})
	keys := stringPoolUTF8([]string{"icon"})

	// The type spec: one entry, which varies with no configuration.
	var spec bytes.Buffer
	le16(&spec, 0x0202)
	le16(&spec, 16)
	le32(&spec, 16+4)
	spec.Write([]byte{1, 0, 0, 0}) // type 1, drawable
	le32(&spec, 1)
	le32(&spec, 0)

	// The type: its configuration, nodpi from Android 1.6 on, then the
	// entry's offset, then the entry, key 0, a string, the global pool's 0.
	const typeHeader = 20 + 64
	var kind bytes.Buffer
	le16(&kind, 0x0201)
	le16(&kind, typeHeader)
	le32(&kind, typeHeader+4+16)
	kind.Write([]byte{1, 0, 0, 0})
	le32(&kind, 1)
	le32(&kind, typeHeader+4)
	config := make([]byte, 64)
	binary.LittleEndian.PutUint32(config, 64)
	binary.LittleEndian.PutUint16(config[14:], 0xffff) // density: nodpi
	binary.LittleEndian.PutUint16(config[24:], 4)      // sdkVersion
	kind.Write(config)
	le32(&kind, 0)
	le16(&kind, 8)
	le16(&kind, 0)
	le32(&kind, 0)
	le16(&kind, 8)
	kind.WriteByte(0)
	kind.WriteByte(valueString)
	le32(&kind, 0)

	// The package, 0x7f, named after the app, with its type and key names.
	const packageHeader = 8 + 4 + 256 + 4*5
	var pkg bytes.Buffer
	le16(&pkg, 0x0200)
	le16(&pkg, packageHeader)
	le32(&pkg, uint32(packageHeader+len(types)+len(keys)+spec.Len()+kind.Len()))
	le32(&pkg, 0x7f)
	name := make([]uint16, 128)
	copy(name[:127], utf16.Encode([]rune(id)))
	for _, unit := range name {
		le16(&pkg, unit)
	}
	le32(&pkg, packageHeader)                    // the type names
	le32(&pkg, 1)                                // the last public type
	le32(&pkg, uint32(packageHeader+len(types))) // the key names
	le32(&pkg, 1)                                // the last public key
	le32(&pkg, 0)                                // no type ID offset
	pkg.Write(types)
	pkg.Write(keys)
	pkg.Write(spec.Bytes())
	pkg.Write(kind.Bytes())

	values := stringPoolUTF8([]string{apkIconPath})
	var table bytes.Buffer
	le16(&table, 0x0002)
	le16(&table, 12)
	le32(&table, uint32(12+len(values)+pkg.Len()))
	le32(&table, 1)
	table.Write(values)
	table.Write(pkg.Bytes())
	return table.Bytes()
}

// stringPoolUTF8 writes a string pool in UTF-8, as resource tables keep their
// names: each string after its length in characters and in bytes, ending with
// a zero. The strings are short names and paths, under 128 bytes each.
func stringPoolUTF8(strs []string) []byte {
	var data bytes.Buffer
	offsets := make([]uint32, 0, len(strs))
	for _, s := range strs {
		offsets = append(offsets, uint32(data.Len()))
		data.WriteByte(byte(len([]rune(s))))
		data.WriteByte(byte(len(s)))
		data.WriteString(s)
		data.WriteByte(0)
	}
	for data.Len()%4 != 0 {
		data.WriteByte(0)
	}
	const header = 28
	start := header + 4*len(strs)
	out := make([]byte, start, start+data.Len())
	binary.LittleEndian.PutUint16(out, 0x0001)
	binary.LittleEndian.PutUint16(out[2:], header)
	binary.LittleEndian.PutUint32(out[4:], uint32(start+data.Len()))
	binary.LittleEndian.PutUint32(out[8:], uint32(len(strs)))
	binary.LittleEndian.PutUint32(out[16:], 1<<8) // UTF-8
	binary.LittleEndian.PutUint32(out[20:], uint32(start))
	for i, offset := range offsets {
		binary.LittleEndian.PutUint32(out[header+4*i:], offset)
	}
	return append(out, data.Bytes()...)
}

// The numbers of APK Signature Scheme v2.
const (
	apkSigBlockMagic  = "APK Sig Block 42"
	apkSigV2ID        = 0x7109871a
	apkSigRSASHA256   = 0x0103 // RSASSA-PKCS1-v1_5 with SHA2-256
	apkDigestChunk    = 1 << 20
	zipEndOfDirectory = "PK\x05\x06"
)

// lengthPrefixed returns data after its length, in four bytes, as the
// signing block nests its values.
func lengthPrefixed(data []byte) []byte {
	out := make([]byte, 4+len(data))
	binary.LittleEndian.PutUint32(out, uint32(len(data)))
	copy(out[4:], data)
	return out
}

// apkDigest is v2's digest of an APK's sections: each megabyte's SHA-256,
// and the SHA-256 of those.
func apkDigest(sections ...[]byte) []byte {
	var chunks [][]byte
	for _, section := range sections {
		for start := 0; start < len(section); start += apkDigestChunk {
			end := min(start+apkDigestChunk, len(section))
			h := sha256.New()
			var prefix [5]byte
			prefix[0] = 0xa5
			binary.LittleEndian.PutUint32(prefix[1:], uint32(end-start))
			h.Write(prefix[:])
			h.Write(section[start:end])
			chunks = append(chunks, h.Sum(nil))
		}
	}
	top := sha256.New()
	var prefix [5]byte
	prefix[0] = 0x5a
	binary.LittleEndian.PutUint32(prefix[1:], uint32(len(chunks)))
	top.Write(prefix[:])
	for _, chunk := range chunks {
		top.Write(chunk)
	}
	return top.Sum(nil)
}

// zipSections splits a zip into what v2 signs: its entries, its central
// directory and the end of the central directory.
func zipSections(apk []byte) (entries, directory, end []byte, err error) {
	at := bytes.LastIndex(apk, []byte(zipEndOfDirectory))
	if at < 0 || len(apk)-at < 22 {
		return nil, nil, nil, errors.New("the zip has no end of central directory")
	}
	start := int(binary.LittleEndian.Uint32(apk[at+16:]))
	if start > at {
		return nil, nil, nil, errors.New("the zip's central directory is past its end")
	}
	return apk[:start], apk[start:at], apk[at:], nil
}

// signAPK signs a zip with APK Signature Scheme v2: one signer, the key's,
// with its certificate, in a signing block between the entries and the
// central directory.
func signAPK(apk []byte, key *rsa.PrivateKey, cert []byte) ([]byte, error) {
	entries, directory, end, err := zipSections(apk)
	if err != nil {
		return nil, err
	}
	digest := apkDigest(entries, directory, end)

	var digestEntry bytes.Buffer
	_ = binary.Write(&digestEntry, binary.LittleEndian, uint32(apkSigRSASHA256))
	digestEntry.Write(lengthPrefixed(digest))
	var signedData bytes.Buffer
	signedData.Write(lengthPrefixed(lengthPrefixed(digestEntry.Bytes())))
	signedData.Write(lengthPrefixed(lengthPrefixed(cert)))
	signedData.Write(lengthPrefixed(nil)) // no additional attributes

	sum := sha256.Sum256(signedData.Bytes())
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return nil, err
	}
	var signatureEntry bytes.Buffer
	_ = binary.Write(&signatureEntry, binary.LittleEndian, uint32(apkSigRSASHA256))
	signatureEntry.Write(lengthPrefixed(signature))
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}
	var signer bytes.Buffer
	signer.Write(lengthPrefixed(signedData.Bytes()))
	signer.Write(lengthPrefixed(lengthPrefixed(signatureEntry.Bytes())))
	signer.Write(lengthPrefixed(public))
	value := lengthPrefixed(lengthPrefixed(signer.Bytes()))

	// The signing block: its size, the ID and value, its size again, and the
	// magic words.
	var pair bytes.Buffer
	_ = binary.Write(&pair, binary.LittleEndian, uint64(4+len(value)))
	_ = binary.Write(&pair, binary.LittleEndian, uint32(apkSigV2ID))
	pair.Write(value)
	size := uint64(pair.Len() + 8 + len(apkSigBlockMagic))
	var block bytes.Buffer
	_ = binary.Write(&block, binary.LittleEndian, size)
	block.Write(pair.Bytes())
	_ = binary.Write(&block, binary.LittleEndian, size)
	block.WriteString(apkSigBlockMagic)

	// The end of the central directory now says the directory starts after
	// the block; v2's digest covers it as it was, which is how Android checks
	// it.
	newEnd := slices.Clone(end)
	binary.LittleEndian.PutUint32(newEnd[16:], uint32(len(entries)+block.Len()))
	return slices.Concat(entries, block.Bytes(), directory, newEnd), nil
}

// loadSigningKey reads the RSA key and its certificate from a PEM file, or
// makes them and writes the file when there is none.
func loadSigningKey(path, name string) (key *rsa.PrivateKey, cert []byte, made bool, err error) {
	if raw, err := os.ReadFile(path); err == nil {
		for rest := raw; ; {
			var block *pem.Block
			block, rest = pem.Decode(rest)
			if block == nil {
				break
			}
			switch block.Type {
			case "RSA PRIVATE KEY":
				if key, err = x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
					return nil, nil, false, fmt.Errorf("%s: %w", path, err)
				}
			case "CERTIFICATE":
				cert = block.Bytes
			}
		}
		if key == nil || cert == nil {
			return nil, nil, false, fmt.Errorf("%s has no RSA key and certificate in it", path)
		}
		return key, cert, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, err
	}
	key, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, false, err
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(30, 0, 0),
	}
	cert, err = x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, false, err
	}
	var out bytes.Buffer
	_ = pem.Encode(&out, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: cert})
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, nil, false, err
	}
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		return nil, nil, false, err
	}
	return key, cert, true, nil
}
