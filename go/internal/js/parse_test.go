package js

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// FuzzParse holds Parse and Member to encoding/json, document for document. Run it with
// go test -fuzz FuzzParse after changing the reader.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		`{"a":[1,2.5e-3,-0,true,false,null,"x\u00e9\ud83c\udf0d\n"],"a":{}}`, ` [ ] `, `1E+2`, `01`, `-`, `nul`, ``,
		`{"a":1,}`, `[1 2]`, `"\u12"`, `{"\u0000":"\/"}`, "\ufeff1", "\"\x7f\"", "\"\xff\xc0\"",
		`{"a" : {"b":"]}\"\\"} ,"\u0061":[ -1e2 , "," ], "c":7}`,
		`"\ud800"`, `"\udc00\ud800"`, `"\ud83cx"`, `"\ud83c\u0041"`, `"\ud800\ud800\udc00"`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var want any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		valid := json.Valid(data) && dec.Decode(&want) == nil
		got, ok := Parse(data)
		if ok != valid || ok && !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %#v %v, encoding/json %#v %v", data, got, ok, want, valid)
		}
		var fields map[string]json.RawMessage
		if !ok || !IsObject(got) || json.Unmarshal(data, &fields) != nil {
			return
		}
		for key, want := range fields {
			if got := Member(data, key); !bytes.Equal(got, want) {
				t.Fatalf("%q: member %q is %q, encoding/json %q", data, key, got, want)
			}
		}
	})
}
