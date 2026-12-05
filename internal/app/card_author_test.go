package app

import (
	"testing"

	"douyin/internal/dy"
)

// A card's @作者 opens that author's page; the card around it does not play.
func TestCardAuthorOpensAuthorNotVideo(t *testing.T) {
	p := &page{title: "搜索：甲", grid: true, done: true, list: []*slot{
		{v: dy.Video{ID: "v1", Desc: "第一个", Author: "作者甲", AuthorID: "u1"}},
		{v: dy.Video{ID: "v2", Desc: "第二个", Author: "作者乙", AuthorID: "u2"}},
	}}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.open(p)
	var opened []string
	a.openAuthorFn = func(_ *page, name, id string) { opened = append(opened, name+" "+id) }
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("@作者甲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 || opened[0] != "作者甲 u1" {
		t.Fatalf("author presses = %q", opened)
	}
	if a.cur() != p || p.playing {
		t.Fatalf("card played: cur %q, playing %v", a.cur().title, p.playing)
	}
}
