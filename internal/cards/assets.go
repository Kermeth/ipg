package cards

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

// Archive limits. A .charx card or an expression pack is a ZIP from a stranger: the file count,
// each entry and the total are bounded by what is actually read, never by what a header claims.
const (
	// MaxArchive bounds a .charx or expression pack file.
	MaxArchive = MaxInput
	// MaxAsset bounds one image inside a card or pack, as it comes out of the archive.
	MaxAsset        = 8 << 20
	maxArchiveFiles = 512
	maxArchiveTotal = 160 << 20
	// maxAssetChunks bounds how many embedded assets a PNG card may carry.
	maxAssetChunks = 128
)

const zipSignature = "PK\x03\x04"

// assetRef is one entry of a V3 card's "assets" list.
type assetRef struct {
	Type string `json:"type"`
	Name string `json:"name"`
	URI  string `json:"uri"`
}

// assetRefs reads a V3 card's asset list tolerantly: anything unreadable is skipped.
func assetRefs(raw json.RawMessage) []assetRef {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []assetRef
	for _, r := range list {
		var a assetRef
		if json.Unmarshal(r, &a) == nil && a.URI != "" {
			out = append(out, a)
		}
	}
	return out
}

// readZip returns the entries of an archive that want accepts, by name. Directories and
// entries past MaxAsset are skipped; past maxArchiveFiles entries, or maxArchiveTotal bytes
// read, the archive is refused.
func readZip(data []byte, want func(name string) bool) (map[string][]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: not a readable archive", ErrNotACard)
	}
	if len(r.File) > maxArchiveFiles {
		return nil, fmt.Errorf("%w: %d files in the archive", ErrNotACard, len(r.File))
	}
	out := map[string][]byte{}
	total := 0
	for _, f := range r.File {
		if f.FileInfo().IsDir() || !want(f.Name) || f.UncompressedSize64 > MaxAsset {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		// The header's size is not trusted: read at most one byte past the cap.
		b, err := io.ReadAll(io.LimitReader(rc, MaxAsset+1))
		rc.Close()
		if err != nil || len(b) > MaxAsset {
			continue
		}
		if total += len(b); total > maxArchiveTotal {
			return nil, fmt.Errorf("%w: the archive expands past %d bytes", ErrNotACard, maxArchiveTotal)
		}
		out[f.Name] = b
	}
	return out, nil
}

// imageExt says a file name is an image.
func imageExt(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return false
}

// ExpressionPack reads an expression pack: a ZIP of images each named after its expression
// ("joy.png"), as SillyTavern shares them, in any folder. It returns the images by label, and
// the names of image files whose name is not a usable label. Mac resource forks and hidden
// files are ignored; the first of two images for one label wins.
func ExpressionPack(data []byte) (map[string][]byte, []string, error) {
	if len(data) > MaxArchive {
		return nil, nil, fmt.Errorf("%w: %d bytes is over the %d limit", ErrNotACard, len(data), MaxArchive)
	}
	if !bytes.HasPrefix(data, []byte(zipSignature)) {
		return nil, nil, fmt.Errorf("%w: not a ZIP", ErrNotACard)
	}
	files, err := readZip(data, func(name string) bool {
		base := path.Base(name)
		return imageExt(name) && !strings.Contains(name, "__MACOSX") && !strings.HasPrefix(base, ".")
	})
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	out := map[string][]byte{}
	var skipped []string
	for _, n := range names {
		base := path.Base(n)
		label := ExpressionLabel(strings.TrimSuffix(base, path.Ext(base)))
		switch {
		case label == "":
			skipped = append(skipped, base)
		case out[label] == nil:
			out[label] = files[n]
		}
	}
	return out, skipped, nil
}

// fromCharX reads a .charx card: a ZIP holding card.json and the files its assets point at
// ("embeded://assets/..."; the spec spells it so). The main icon becomes the portrait and the
// emotion assets the expressions.
func fromCharX(data []byte) (Card, error) {
	files, err := readZip(data, func(name string) bool {
		return name == "card.json" || strings.HasPrefix(name, "assets/")
	})
	if err != nil {
		return Card{}, err
	}
	raw, ok := files["card.json"]
	if !ok {
		return Card{}, fmt.Errorf("%w: the archive holds no card.json", ErrNotACard)
	}
	c, err := fromJSON(raw)
	if err != nil {
		return Card{}, err
	}
	c.resolveAssets(func(uri string) []byte {
		for _, scheme := range []string{"embeded://", "embedded://"} {
			if p, ok := strings.CutPrefix(uri, scheme); ok {
				return files[strings.TrimPrefix(p, "/")]
			}
		}
		return nil
	})
	return c, nil
}

// resolveAssets fills the portrait (the "main" icon, unless the card already has one) and the
// embedded expression images from the card's asset list, through find.
func (c *Card) resolveAssets(find func(uri string) []byte) {
	for _, a := range c.assets {
		b := find(a.URI)
		if len(b) == 0 {
			continue
		}
		switch {
		case a.Type == "icon" && c.Image == nil:
			c.Image = b
		case a.Type == "emotion":
			label := ExpressionLabel(a.Name)
			if label == "" || len(c.ExpressionImages) >= MaxExpressionLinks {
				continue
			}
			if c.ExpressionImages == nil {
				c.ExpressionImages = map[string][]byte{}
			}
			if c.ExpressionImages[label] == nil {
				c.ExpressionImages[label] = b
			}
		}
	}
}

// assetChunkKey is the PNG text keyword prefix for an embedded asset; its uri is "__asset:" and
// what follows the prefix (with or without a ':').
const assetChunkKey = "chara-ext-asset_"

// decodeAsset decodes one embedded asset's base64, bounded by MaxAsset.
func decodeAsset(raw []byte) []byte {
	text := strings.TrimSpace(string(raw))
	if len(text) > MaxAsset*4/3+8 {
		return nil
	}
	if out, err := base64.StdEncoding.DecodeString(text); err == nil {
		return out
	}
	out, _ := base64.RawStdEncoding.DecodeString(text)
	return out
}

// pngAssetFinder resolves "__asset:<key>" uris against the asset chunks of a PNG card.
func pngAssetFinder(chunks map[string][]byte) func(uri string) []byte {
	return func(uri string) []byte {
		key, ok := strings.CutPrefix(uri, "__asset:")
		if !ok {
			return nil
		}
		if raw, ok := chunks[key]; ok {
			return decodeAsset(raw)
		}
		return nil
	}
}

// withoutText copies a PNG without its text chunks: the picture alone, for the portrait, when
// the card's text (embedded assets above all) would push the file past what a portrait reads.
func withoutText(data []byte) []byte {
	out := []byte(pngSignature)
	rest := data[len(pngSignature):]
	for chunks := 0; chunks < maxChunks*4 && len(rest) >= 12; chunks++ {
		length := int(uint32(rest[0])<<24 | uint32(rest[1])<<16 | uint32(rest[2])<<8 | uint32(rest[3]))
		if length < 0 || 12+length > len(rest) {
			break
		}
		kind := string(rest[4:8])
		if kind != "tEXt" && kind != "zTXt" && kind != "iTXt" {
			out = append(out, rest[:12+length]...)
		}
		rest = rest[12+length:]
		if kind == "IEND" {
			break
		}
	}
	return out
}
