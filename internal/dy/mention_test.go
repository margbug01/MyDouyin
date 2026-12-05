package dy

import (
	"encoding/json"
	"testing"
)

// A caption's text_extra names the @某人 it holds, by UTF-16 offsets: an
// emoji before them shifts nothing, an offset inside its surrogate pair names
// no one, and a #话题 carries no sec_uid.
func TestVideoMentions(t *testing.T) {
	var a aweme
	if err := json.Unmarshal([]byte(`{
		"desc":"👋 @甲 和 @乙，去 #风景",
		"text_extra":[
			{"start":3,"end":5,"type":0,"sec_uid":"s1"},
			{"start":4,"end":4,"type":0,"sec_uid":"inside"},
			{"start":8,"end":10,"type":0,"sec_uid":"s2"},
			{"start":13,"end":16,"type":1,"sec_uid":"s3"},
			{"start":2,"end":10,"type":5,"search_text":"风景"}
		]
	}`), &a); err != nil {
		t.Fatal(err)
	}
	got := a.mentions()
	if len(got) != 2 || got[0] != (Mention{Name: "甲", SecUID: "s1"}) || got[1] != (Mention{Name: "乙", SecUID: "s2"}) {
		t.Fatalf("mentions = %+v", got)
	}
	v := Video{Mentions: got}
	if id := v.MentionID("乙"); id != "s2" {
		t.Fatalf("MentionID(乙) = %q", id)
	}
	if id := v.MentionID("丙"); id != "" {
		t.Fatalf("MentionID(丙) = %q", id)
	}
}
