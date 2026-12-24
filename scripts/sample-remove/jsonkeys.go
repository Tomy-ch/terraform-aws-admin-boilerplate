package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// jsonKey は、サンプルだけが JSON の宣言へ持ち込んだ object のキー。JSON は印を持てないので、manifest が名指す。
type jsonKey struct {
	// file は、リポジトリのルートからの相対パス。
	file string
	// object は、最上位からキーを持つ object までのキーの並び。
	object []string
	key    string
}

var (
	errMissingJSONKey = xerrors.New("❌ manifest の JSON のキーが宣言にありません")
	errJSONShape      = xerrors.New("❌ manifest の JSON のキーを持つ object を読めません")
)

// jsonMember は、object の1つの項。valStart と valEnd は object の中での値の位置。
type jsonMember struct {
	key      string
	valStart int
	valEnd   int
}

// dropJSONKeys は、manifest の JSON のキーを、宣言のほかの字面を変えずに外す書き換えを p へ加えます。キーか、それを
// 持つ object が無ければ誤りにする —— 消えたキーの名指しが残ると、後で同じ名前を足したときに黙って外す。書き換えた後に
// JSON として読めること、外したキーが残らないことを確かめる。
func dropJSONKeys(root string, ds []domain, p *plan) error {
	byFile := map[string][]jsonKey{}
	var files []string
	for _, d := range ds {
		for _, k := range d.jsonKeys {
			if _, ok := byFile[k.file]; !ok {
				files = append(files, k.file)
			}
			byFile[k.file] = append(byFile[k.file], k)
		}
	}
	slices.Sort(files)
	for _, f := range files {
		if err := dropFileKeys(root, f, byFile[f], p); err != nil {
			return err
		}
	}
	return nil
}

// dropFileKeys は、ファイル f から keys を外した字面を p の書き換えに加えます。先の段が f を書き換えていれば、その上に重ねる。
func dropFileKeys(root, f string, keys []jsonKey, p *plan) error {
	raw, err := plannedContent(root, f, p)
	if err != nil {
		return err
	}
	var dropped []string
	for _, k := range keys {
		if raw, err = removeMember(raw, k.object, k.key); err != nil {
			return xerrors.Wrapf(err, "%s: %s", f, keyLabel(k))
		}
		dropped = append(dropped, f+": "+keyLabel(k))
	}
	if !json.Valid(raw) {
		return xerrors.Wrapf(errJSONShape, "%s: 書き換えた後に JSON として読めません", f)
	}
	for _, k := range keys {
		if _, err := removeMember(raw, k.object, k.key); !xerrors.Is(err, errMissingJSONKey) {
			return xerrors.Wrapf(errStillListed, "%s: %s", f, keyLabel(k))
		}
	}
	p.writes[f] = string(raw)
	p.droppedJSONKeys = append(p.droppedJSONKeys, dropped...)
	return nil
}

// keyLabel は、キーを object のキーの並びとともに報告の形にします。
func keyLabel(k jsonKey) string {
	return strings.Join(append(slices.Clone(k.object), k.key), " > ")
}

// removeMember は、raw の object の並び path の先の object から、キー key の項を外した字面を返します。ほかの字面は変えない。
func removeMember(raw []byte, path []string, key string) ([]byte, error) {
	start, end := 0, len(raw)
	for _, step := range path {
		ms, err := members(raw[start:end])
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(ms, func(m jsonMember) bool { return m.key == step })
		if i < 0 {
			return nil, xerrors.Wrapf(errJSONShape, "%s がありません", step)
		}
		start, end = start+ms[i].valStart, start+ms[i].valEnd
	}
	obj := raw[start:end]
	ms, err := members(obj)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ms, func(m jsonMember) bool { return m.key == key })
	if i < 0 {
		return nil, errMissingJSONKey
	}
	cutFrom, cutTo, err := memberCut(obj, ms, i)
	if err != nil {
		return nil, err
	}
	return slices.Concat(raw[:start+cutFrom], raw[start+cutTo:]), nil
}

// memberCut は、object obj から項 ms[i] を外すために切る範囲を返します。2つ目以降の項は、前の項の値の後ろから自分の値の
// 終わりまで（前に置いた区切りを含む）。最初の項は、`{` の後ろから後ろの区切りまで（項が1つだけなら自分の値の終わりまで）。
func memberCut(obj []byte, ms []jsonMember, i int) (int, int, error) {
	if i < 0 || i >= len(ms) {
		return 0, 0, xerrors.Wrap(errJSONShape, "項の位置が範囲の外です")
	}
	if i > 0 {
		pair := ms[i-1 : i+1]
		return pair[0].valEnd, pair[1].valEnd, nil
	}
	open := bytes.IndexByte(obj, '{') + 1
	if len(ms) == 1 {
		return open, ms[0].valEnd, nil
	}
	comma := bytes.IndexByte(obj[ms[0].valEnd:], ',')
	if comma < 0 {
		return 0, 0, xerrors.Wrap(errJSONShape, "項の区切りがありません")
	}
	return open, ms[0].valEnd + comma + 1, nil
}

// members は、object obj の項を、書かれた順で返します。object でなければ errJSONShape。
func members(obj []byte) ([]jsonMember, error) {
	dec := json.NewDecoder(bytes.NewReader(obj))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, xerrors.Wrap(errJSONShape, "object ではありません")
	}
	var out []jsonMember
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, xerrors.Wrap(errJSONShape, err.Error())
		}
		key, ok := t.(string)
		if !ok {
			return nil, xerrors.Wrap(errJSONShape, "キーが文字列ではありません")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, xerrors.Wrap(errJSONShape, err.Error())
		}
		end := int(dec.InputOffset())
		out = append(out, jsonMember{key: key, valStart: end - len(v), valEnd: end})
	}
	return out, nil
}

// plannedContent は、p が既に書き換えを持つならその字面を、無ければ root のファイルの字面を返します。
func plannedContent(root, f string, p *plan) ([]byte, error) {
	if c, ok := p.writes[f]; ok {
		return []byte(c), nil
	}
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(root, f)))
	if err != nil {
		return nil, readErr(f, err)
	}
	return raw, nil
}
