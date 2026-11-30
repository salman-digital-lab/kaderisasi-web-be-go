package validators

import (
	"errors"
	"strings"
	"testing"

	"kaderisasi/web/internal/js"
	"kaderisasi/web/internal/vine"
)

func TestProfileLengthsMatchColumns(t *testing.T) {
	object := func(pairs ...string) js.Value {
		v := js.Value{Kind: 'o', Fields: map[string]js.Value{}}
		for i := 0; i < len(pairs); i += 2 {
			v.Keys = append(v.Keys, pairs[i])
			v.Fields[pairs[i]] = js.Value{Kind: 's', String: pairs[i+1]}
		}
		return v
	}
	for name, c := range map[string]struct {
		body js.Value
		want []string
	}{
		"at the limit":                      {object("instagram", strings.Repeat("a", 50), "whatsapp", strings.Repeat("1", 35)), nil},
		"pasted profile link":               {object("instagram", "https://www.instagram.com/some.member.name?igsh=MXg0ZGQ2cGZ6"), []string{"instagram"}},
		"multibyte counts as one character": {object("line", strings.Repeat("é", 50)), nil},
		"every over-long field is reported": {object("whatsapp", strings.Repeat("1", 36), "country", strings.Repeat("a", 101)), []string{"whatsapp", "country"}},
		"absent fields":                     {object(), nil},
	} {
		var got []string
		if invalid, ok := errors.AsType[*vine.Error](ProfileLengths(c.body)); ok {
			for _, issue := range invalid.Issues {
				got = append(got, issue.Field)
			}
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
	invalid, ok := errors.AsType[*vine.Error](ProfileLengths(object("instagram", strings.Repeat("a", 51))))
	if !ok || invalid.Issues[0].Message != "The instagram field must not be greater than 50 characters" {
		t.Errorf("message: %v", invalid)
	}
}
