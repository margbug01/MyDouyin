package app

import (
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// A caption's #话题 is Douyin's yellow and a shade lighter under the pointer;
// an @某人 keeps the caption's own white.
func TestCaptionLinkInk(t *testing.T) {
	caption := ui.RGBA(255, 255, 255, 0.88)
	tag := descLinkInk('#', caption, false)
	if tag.R != 0xf1 || tag.G != 0xc9 || tag.B != 0x41 || tag.A != 0xff {
		t.Fatalf("hashtag ink = %+v, want #f1c941", tag)
	}
	hover := descLinkInk('#', caption, true)
	if hover.R <= tag.R || hover.G <= tag.G || hover.B <= tag.B {
		t.Fatalf("hover ink %+v is not lighter than %+v", hover, tag)
	}
	if at := descLinkInk('@', caption, false); at != caption {
		t.Fatalf("mention ink = %+v, want the caption's %+v", at, caption)
	}
	if at := descLinkInk('@', caption, true); at.R != 255 || at.G != 255 || at.B != 255 || at.A != 255 {
		t.Fatalf("hovered mention ink = %+v, want white", at)
	}
}

// A caption's #话题 and @某人 are found whole, with the Chinese punctuation
// after them left out of the name.
func TestSplitDescLinks(t *testing.T) {
	text := "看 #风景 和 @某人，还有 #末。没有标签"
	got := splitDescLinks(text)
	want := []string{"#风景", "@某人", "#末"}
	if len(got) != len(want) {
		t.Fatalf("links = %+v", got)
	}
	for i, w := range want {
		if got[i].text != w || text[got[i].start:got[i].end] != w {
			t.Fatalf("link %d = %+v, want %q", i, got[i], w)
		}
	}
	if links := splitDescLinks("没有标签也没有提到谁"); len(links) != 0 {
		t.Fatalf("plain text found links: %+v", links)
	}
}

// An @某人 in a caption is a press that opens that author: the video's own
// author needs no lookup.
func TestCaptionMentionOpensAuthor(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	p := a.cur()
	p.list[0].v = dy.Video{ID: "v", Author: "甲", AuthorID: "u1", Desc: "看 @甲 与 #风景"}
	var opened []string
	a.openAuthorFn = func(_ *page, name, id string) { opened = append(opened, name+" "+id) }
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("@甲") || !tt.HasText("#风景") {
		t.Fatalf("caption links not drawn: %q", tt.Texts())
	}
	if err := tt.Click("@甲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 || opened[0] != "甲 u1" {
		t.Fatalf("mention presses = %q", opened)
	}
	if p.playing {
		t.Fatal("the feed played under the mention")
	}
}

// An @name Douyin names in the caption opens by the sec_uid it gave, not by
// searching the nickname, which two people may share.
func TestCaptionMentionOpensNamedUser(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	p := a.cur()
	p.list[0].v = dy.Video{ID: "v", Author: "甲", AuthorID: "u1", Desc: "看 @乙", Mentions: []dy.Mention{{Name: "乙", SecUID: "s2"}}}
	var opened []string
	a.openAuthorFn = func(_ *page, name, id string) { opened = append(opened, name+" "+id) }
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("@乙"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 || opened[0] != "乙 s2" {
		t.Fatalf("mention presses = %q", opened)
	}
}
