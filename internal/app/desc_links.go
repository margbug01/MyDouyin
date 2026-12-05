package app

import (
	"regexp"
	"strings"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// descLink is one clickable span of a caption: a #话题 opens its search, and
// an @某人 opens that author's page. Text between spans stays plain.
type descLink struct {
	start, end int
	kind       byte // '#' or '@'
	text       string
}

// descToken is a #话题 or @某人: it runs to a space, another #/@, or the
// punctuation that ends it in a sentence, so "@甲，还有" stops at the comma.
var descToken = regexp.MustCompile(`[#@][^\s#@，。！？、：；,.!?:;（）()]+`)

// splitDescLinks finds the #话题 and @某人 tokens of text. A trailing rune of
// Chinese punctuation is left out of the token so it is not searched as part
// of the name.
func splitDescLinks(text string) []descLink {
	var out []descLink
	for _, loc := range descToken.FindAllStringIndex(text, -1) {
		start, end := loc[0], loc[1]
		for end > start+1 && strings.ContainsRune("，。！？、：；,.!?:;）)", rune(text[end-1])) {
			end--
		}
		if end > start+1 {
			out = append(out, descLink{start: start, end: end, kind: text[start], text: text[start:end]})
		}
	}
	return out
}

// Douyin inks a caption's #话题 yellow over the video, and a shade lighter
// under the pointer; an @某人 stays the caption's white. Both carry the
// caption's own shadow, so they still read on a bright frame.
var (
	descTag      = ui.Hex("#f1c941")
	descTagHover = ui.Hex("#ffd75e")
)

// descLinkInk is the colour a caption link is drawn in: a #话题 yellow, an
// @某人 the caption's own, each brighter while hovered.
func descLinkInk(kind byte, color ui.Color, hovered bool) ui.Color {
	if kind != '#' {
		if hovered {
			return ui.RGBA(255, 255, 255, 1)
		}
		return color
	}
	if hovered {
		return descTagHover
	}
	return descTag
}

// descText draws a caption with its #话题 and @某人 as links: they brighten
// on hover, over the paragraph's own wrapping and two-line cut. A link
// underlines on hover in MyGo, so theirs is drawn in a transparent
// decoration colour: colour alone marks them. It reports whether one of them
// is hovered so the caller can keep the overlay up.
func (a *app) descText(c *ui.Context, p *page, s *slot, text string, size float32, color ui.Color, hovered *bool) {
	links := splitDescLinks(text)
	if len(links) == 0 {
		ui.Text(c, text).FontSize(size).TextColor(color).MaxLines(2).TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.4))
		return
	}
	spans := func(from, to int) []ui.Span {
		if from >= to {
			return nil
		}
		return []ui.Span{{Text: text[from:to]}}
	}
	rt := ui.RichText(c, spans(0, links[0].start)...).FontSize(size).TextColor(color).
		MaxLines(2).TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.4))
	rt.Children(func() {
		last := 0
		for _, link := range links {
			if last < link.start {
				ui.RichText(c, spans(last, link.start)...)
			}
			a.descLinkButton(c, p, s, link, size, color, hovered)
			last = link.end
		}
		if last < len(text) {
			ui.RichText(c, spans(last, len(text))...)
		}
	})
}

// descLinkButton is one #话题 or @某人 in a caption: a #话题 in Douyin's
// yellow, a pointer cursor, and no underline; hover brightens it.
func (a *app) descLinkButton(c *ui.Context, p *page, s *slot, link descLink, size float32, color ui.Color, hovered *bool) {
	b := ui.Link(c.Key("desc-link:"+string(link.kind)+link.text), link.text, "").FontSize(size).
		TextColor(descLinkInk(link.kind, color, false)).
		DecorationColor(ui.RGBA(0, 0, 0, 0)).
		TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.4))
	if b.Hovered() {
		b.TextColor(descLinkInk(link.kind, color, true))
		if hovered != nil {
			*hovered = true
		}
	}
	if b.Clicked() {
		switch link.kind {
		case '#':
			a.search(strings.TrimPrefix(link.text, "#"))
		case '@':
			a.openDescMention(p, s, strings.TrimPrefix(link.text, "@"))
		}
	}
}

// openDescMention opens an @name in a caption. The video's own author needs
// no lookup; anyone else Douyin names in the caption's text_extra is opened
// by that sec_uid, so a nickname two people share is not guessed at. Without
// one, the platform's user search is asked, and it opens the profile only
// when exactly one user answers to the name.
func (a *app) openDescMention(p *page, s *slot, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if s != nil {
		if s.v.Author == name {
			a.openAuthorHandle(p, s.v.Author, s.v.AuthorID, s.v.AuthorHandle)
			return
		}
		if id := s.v.MentionID(name); id != "" {
			a.openAuthorHandle(p, name, id, "")
			return
		}
	}
	switch {
	case a.isTikTok() && a.tt != nil:
		a.searchMention(p, name, a.tt.SearchUsers)
	case a.c != nil:
		a.searchMention(p, name, a.c.SearchUsers)
	default:
		a.search(name)
	}
}

// searchMention opens the user the search finds under name. Nicknames repeat,
// so several exact matches open the search for the name instead of opening
// whichever came first.
func (a *app) searchMention(p *page, name string, find func(string) ([]dy.User, error)) {
	go func() {
		us, err := find(name)
		a.post(func() {
			if err != nil {
				a.search(name)
				return
			}
			var id, handle string
			found := 0
			for _, u := range us {
				if strings.EqualFold(u.Name, name) || strings.EqualFold(u.Handle, name) {
					id, handle = u.ID, u.Handle
					found++
				}
			}
			if found == 1 {
				a.openAuthorHandle(p, name, id, handle)
				return
			}
			a.search(name)
		})
	}()
}

// signatureText draws an author's signature with @某人 clickable, brightening
// on hover with no underline, over the paragraph's own wrap and two-line cut.
// The signature's author is the profile's own. hover is the palette's ink for
// what is pressed, so the link stays visible in either theme.
func (a *app) signatureText(c *ui.Context, text string, size float32, color, hover ui.Color) {
	sig := strings.Join(strings.Fields(text), " ")
	links := splitDescLinks(sig)
	onlyAt := links[:0]
	for _, l := range links {
		if l.kind == '@' {
			onlyAt = append(onlyAt, l)
		}
	}
	if len(onlyAt) == 0 {
		ui.Text(c, sig).FontSize(size).TextColor(color).MaxLines(2)
		return
	}
	spans := func(from, to int) []ui.Span {
		if from >= to {
			return nil
		}
		return []ui.Span{{Text: sig[from:to]}}
	}
	rt := ui.RichText(c, spans(0, onlyAt[0].start)...).FontSize(size).TextColor(color).MaxLines(2)
	rt.Children(func() {
		last := 0
		for _, link := range onlyAt {
			if last < link.start {
				ui.RichText(c, spans(last, link.start)...)
			}
			b := ui.Link(c.Key("sig-link:"+link.text), link.text, "").FontSize(size).
				TextColor(color).DecorationColor(ui.RGBA(0, 0, 0, 0))
			if b.Hovered() {
				b.TextColor(hover)
			}
			if b.Clicked() {
				a.openDescMention(a.cur(), nil, strings.TrimPrefix(link.text, "@"))
			}
			last = link.end
		}
		if last < len(sig) {
			ui.RichText(c, spans(last, len(sig))...)
		}
	})
}
