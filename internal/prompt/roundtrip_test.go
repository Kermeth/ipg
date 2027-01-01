package prompt

import (
	"encoding/json"
	"reflect"
	"testing"
)

// fill sets every field of v (a pointer) to a non-zero value, recursively, and reports a field
// it cannot set: an unexported field is one the replay bench would lose.
func fill(t *testing.T, v reflect.Value, path string, n *int) {
	t.Helper()
	*n++
	switch v.Kind() {
	case reflect.String:
		v.SetString("s" + path)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64, reflect.Int32:
		v.SetInt(int64(*n))
	case reflect.Float64, reflect.Float32:
		v.SetFloat(float64(*n) + 0.5)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 2, 2)
		for i := range 2 {
			fill(t, s.Index(i), path+"[]", n)
		}
		v.Set(s)
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fill(t, p.Elem(), path, n)
		v.Set(p)
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				t.Errorf("%s.%s is unexported: a capture would lose it", path, f.Name)
				continue
			}
			if f.Tag.Get("json") == "-" {
				t.Errorf("%s.%s is left out of JSON: a capture would lose it", path, f.Name)
				continue
			}
			fill(t, v.Field(i), path+"."+f.Name, n)
		}
	default:
		t.Errorf("%s: cannot keep a %s in a capture", path, v.Kind())
	}
}

// Every parser input must survive being kept as JSON, or a replayed answer is read against a
// different input than the one it was given.
func TestParserInputsRoundTripThroughJSON(t *testing.T) {
	for _, v := range []any{
		&TrackerInput{}, &ExtractInput{}, &MeanwhileInput{}, &PlacesInput{}, &PeopleInput{}, &SetupInput{},
		&SceneCardsInput{}, &SplitInput{}, &TidyInput{}, &DraftInput{}, &PickInput{}, &NextInput{},
		&ReplyInput{}, &SummaryInput{}, &AppearanceInput{}, &OutfitInput{}, &ConceiveInput{}, &SparksInput{}, &ReworkInput{}, &ArcInput{}, &PortraitLookInput{}, &MapTileInput{}, &LoreMatchInput{}, &MapSeaInput{}, &ExpressionPickInput{}, &BackdropReadInput{}, &PortraitOutfitInput{}, &ImageCheckInput{}, &MakePlacesInput{}, &DescribePlaceInput{},
	} {
		n := 0
		fill(t, reflect.ValueOf(v).Elem(), reflect.TypeOf(v).Elem().Name(), &n)
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		back := reflect.New(reflect.TypeOf(v).Elem()).Interface()
		if err := json.Unmarshal(b, back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(v, back) {
			t.Errorf("%T does not round-trip:\n%s", v, b)
		}
	}
}
