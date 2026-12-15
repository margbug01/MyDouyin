package companiond

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"douyin/internal/live"
)

type tuner struct {
	platform     live.Platform
	name         string
	source       *iptv
	base, device string
	slots        chan struct{}
}
type station struct {
	GuideNumber, GuideName, URL string
	room                        live.Channel
}

type tunerPlatform struct {
	id   live.Platform
	name string
}

var tunerPlatforms = []tunerPlatform{
	{"", "MyDouyin"},
	{live.PlatformDouyin, "Douyin"},
	{live.PlatformBili, "Bilibili"},
	{live.PlatformHuya, "Huya"},
	{live.PlatformDouyu, "Douyu"},
}

func (v *iptv) registerTuner(m *http.ServeMux, platform tunerPlatform, addr string, slots chan struct{}) {
	allowed := net.ParseIP(os.Getenv("MYDOUYIN_TUNER_CLIENT"))
	if allowed == nil {
		return
	}
	t := &tuner{platform.id, platform.name, v, "http://" + addr, deviceID(v.sign("tuner" + string(platform.id))), slots}
	for _, path := range []string{"GET /discover.json", "GET /device.xml", "GET /lineup.json", "GET /lineup_status.json", "POST /lineup.post", "GET /xmltv.xml", "GET /auto/{channel}"} {
		m.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			peer, _, _ := net.SplitHostPort(r.RemoteAddr)
			if !allowed.Equal(net.ParseIP(peer)) {
				http.NotFound(w, r)
				return
			}
			t.serve(w, r)
		})
	}
}

// HDHomeRun IDs use a permuted XOR checksum on alternating nibbles.
func deviceID(seed string) string {
	id := "105" + seed[:4]
	perm := [16]int{10, 5, 15, 6, 7, 12, 1, 11, 9, 2, 8, 13, 4, 3, 14, 0}
	check := 0
	for i, c := range id {
		n, _ := strconv.ParseInt(string(c), 16, 8)
		v := int(n)
		if i%2 == 0 {
			v = perm[v]
		}
		check ^= v
	}
	return strings.ToUpper(id) + fmt.Sprintf("%X", check)
}

// Keep assignments for absent rooms as well. Never recycle a number during a feed reorder.
func (t *tuner) savedNumbers(rooms []live.Channel) (map[string]int, error) {
	t.source.mu.Lock()
	defer t.source.mu.Unlock()
	path := filepath.Join(t.source.dir, "iptv-stations.json")
	numbers := make(map[string]int)
	data, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(data, &numbers) != nil || numbers == nil {
			return nil, errors.New("invalid station registry")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	used := map[int]bool{}
	for _, n := range numbers {
		if n < 5000 || n > 8999 || used[n] {
			return nil, errors.New("invalid station number")
		}
		used[n] = true
	}
	changed := false
	for _, ch := range rooms {
		if hotGroup(ch.Group) || !live.IsLivePlatform(ch.Platform) || !roomPattern.MatchString(ch.RoomID) {
			continue
		}
		id := string(ch.Platform) + "/" + ch.RoomID
		if numbers[id] != 0 {
			continue
		}
		if len(used) >= 4000 {
			return nil, errors.New("station registry full")
		}
		h, _ := strconv.ParseUint(t.source.sign(id)[:8], 16, 32)
		n := 5000 + int(h%4000)
		for used[n] {
			n = 5000 + (n-5000+1)%4000
		}
		numbers[id] = n
		used[n] = true
		changed = true
	}
	if changed {
		b, err := json.Marshal(numbers)
		if err != nil {
			return nil, err
		}
		if err = writeAtomic0600(path, b); err != nil {
			return nil, err
		}
	}
	return numbers, nil
}

func (t *tuner) lineup(ctx context.Context) ([]station, error) {
	rooms := t.source.channels(ctx)
	numbers, err := t.savedNumbers(rooms)
	if err != nil {
		return nil, err
	}

	bases := map[live.Platform]int{live.PlatformDouyin: 100, live.PlatformBili: 200, live.PlatformHuya: 300, live.PlatformDouyu: 400}
	var list []station
	ranks := map[live.Platform]int{}
	seen := map[string]bool{}
	for _, ch := range rooms {
		p := ch.Platform
		if t.platform != "" && t.platform != p {
			continue
		}
		id := string(p) + "/" + ch.RoomID
		if bases[p] == 0 || !roomPattern.MatchString(ch.RoomID) || seen[id] {
			continue
		}
		seen[id] = true
		n := 0
		name := cmp.Or(ch.Name, id)
		if hotGroup(ch.Group) {
			ranks[p]++
			if ranks[p] > 20 {
				continue
			}
			n = bases[p] + ranks[p]
			name = fmt.Sprintf("%s%02d", ch.Group, ranks[p])
		} else {
			n = numbers[id]
		}
		number := strconv.Itoa(n)

		list = append(list, station{number, name, t.base + "/auto/v" + number, ch})
		if len(list) >= 400 {
			break
		}
	}
	return list, nil
}

func (t *tuner) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/discover.json":
		writeAdminJSON(w, 200, map[string]any{"FriendlyName": t.name, "Manufacturer": "Silicondust", "ModelNumber": "HDHR3-US", "FirmwareName": "hdhomerun3_atsc", "FirmwareVersion": "20231214", "DeviceID": t.device, "DeviceAuth": t.source.sign("device" + string(t.platform)), "BaseURL": t.base, "LineupURL": t.base + "/lineup.json", "TunerCount": cap(t.slots)})
	case "/device.xml":
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprintf(w, `<root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><URLBase>%s/</URLBase><device><deviceType>urn:schemas-upnp-org:device:MediaServer:1</deviceType><friendlyName>%s</friendlyName><manufacturer>Silicondust</manufacturer><modelName>HDHomeRun</modelName><modelNumber>HDHR3-US</modelNumber><serialNumber>%s</serialNumber><UDN>uuid:%s-0000-0000-0000-000000000000</UDN></device></root>`, t.base, t.name, t.device, t.device)
	case "/lineup_status.json":
		writeAdminJSON(w, 200, map[string]any{"ScanInProgress": 0, "ScanPossible": 1, "Source": "Cable", "SourceList": []string{"Cable"}})
	case "/lineup.post":
		t.source.mu.Lock()
		t.source.expires = time.Time{}
		t.source.mu.Unlock()
		w.WriteHeader(200)
	default:
		stations, err := t.lineup(r.Context())
		if err != nil {
			http.Error(w, "station registry unavailable", 503)
			return
		}
		switch r.URL.Path {
		case "/lineup.json":
			writeAdminJSON(w, 200, stations)
		case "/xmltv.xml":
			writeGuide(w, stations, time.Now().UTC())
		default:
			for _, st := range stations {
				if r.PathValue("channel") == "v"+st.GuideNumber {
					t.stream(w, r, st.room)
					return
				}
			}
			http.NotFound(w, r)
		}
	}
}

type guideChannel struct {
	ID    string   `xml:"id,attr"`
	Names []string `xml:"display-name"`
}
type guideProgramme struct {
	Channel string     `xml:"channel,attr"`
	Start   string     `xml:"start,attr"`
	Stop    string     `xml:"stop,attr"`
	Title   string     `xml:"title"`
	Desc    string     `xml:"desc"`
	Icon    *guideIcon `xml:"icon,omitempty"`
}
type guideIcon struct {
	Src string `xml:"src,attr"`
}

func writeGuide(w http.ResponseWriter, stations []station, now time.Time) {
	var guide struct {
		XMLName  xml.Name         `xml:"tv"`
		Channels []guideChannel   `xml:"channel"`
		Shows    []guideProgramme `xml:"programme"`
	}
	const layout = "20060102150405 -0700"
	start := now.Truncate(time.Hour)
	for _, s := range stations {
		id := s.GuideNumber
		guide.Channels = append(guide.Channels, guideChannel{id, []string{id + " " + s.GuideName, s.GuideName, id}})
		ch := s.room
		show := guideProgramme{id, start.Format(layout), start.Add(time.Hour).Format(layout), cmp.Or(ch.Name, s.GuideName), ch.Programme, nil}
		if u, e := url.Parse(ch.Artwork); e == nil && u.Scheme == "https" && u.Hostname() != "" {
			show.Icon = &guideIcon{ch.Artwork}
		}
		guide.Shows = append(guide.Shows, show)
		// Upcoming live rankings are unknown. Do not project the current host into future slots.
		show.Title = s.GuideName
		show.Desc = "直播内容以开台时为准"
		show.Icon = nil
		show.Start = show.Stop
		show.Stop = start.Add(48 * time.Hour).Format(layout)
		guide.Shows = append(guide.Shows, show)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	io.WriteString(w, xml.Header)
	xml.NewEncoder(w).Encode(guide)
}

func (t *tuner) stream(w http.ResponseWriter, r *http.Request, ch live.Channel) {
	if r.Method == "HEAD" {
		w.Header().Set("Content-Type", "video/mp2t")
		return
	}
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	default:
		http.Error(w, "tuners busy", 503)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(t.source.ctx, cancel)
	defer stop()
	lookup, done := context.WithTimeout(ctx, 18*time.Second)
	plan, err := t.source.resolve(lookup, live.StreamRequest{Platform: ch.Platform, RoomID: ch.RoomID})
	done()
	if err != nil {
		http.Error(w, "no stream", 502)
		return
	}
	format := "mpegts"
	feed := func(dst io.Writer) error { return pumpTS(ctx, dst, ch.Platform, plan) }
	if plan.FlvURL != "" && (plan.HlsURL == "" || ch.Platform != live.PlatformDouyin) {
		res, e := t.openFLV(ctx, ch, plan)
		if e == nil {
			defer res.Body.Close()
			format = "flv"
			feed = func(dst io.Writer) error { _, err := io.Copy(dst, res.Body); return err }
		} else if plan.HlsURL == "" {
			http.Error(w, "no live media", 502)
			return
		}
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-protocol_whitelist", "pipe", "-f", format, "-i", "pipe:0", "-map", "0:v:0", "-map", "0:a:0?", "-c", "copy", "-mpegts_flags", "+resend_headers", "-muxdelay", "0", "-f", "mpegts", "pipe:1")
	serveTransport(w, cmd, cancel, feed)
}

// Closing the input and killing the child also unblocks a producer waiting on a full pipe.
func serveTransport(w http.ResponseWriter, cmd *exec.Cmd, cancel context.CancelFunc, feed func(io.Writer) error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		http.Error(w, "ffmpeg input unavailable", 503)
		return
	}
	defer in.Close()
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		http.Error(w, "ffmpeg unavailable", 503)
		return
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer in.Close()
		if feed(in) != nil {
			cancel()
		}
	}()
	timer := time.AfterFunc(30*time.Second, cancel)
	defer func() {
		timer.Stop()
		cancel()
		cmd.Process.Kill()
		cmd.Wait()
		<-finished
	}()
	var packet [188]byte
	if _, err = io.ReadFull(pipe, packet[:]); err != nil || packet[0] != 0x47 {
		http.Error(w, "no transport stream", 502)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	if _, err = w.Write(packet[:]); err != nil {
		return
	}
	for {
		if !timer.Stop() {
			return
		}
		timer.Reset(30 * time.Second)
		n, e := io.CopyN(w, pipe, 32<<10)
		if e != nil || n == 0 {
			return
		}
	}
}

// Serve all devices on one server so shutdown and the stream budget are shared.
func (s *Server) startTuners(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	public, external, err := net.SplitHostPort(os.Getenv("MYDOUYIN_TUNER_ADDR"))
	if err != nil || net.ParseIP(public) == nil || net.ParseIP(os.Getenv("MYDOUYIN_TUNER_CLIENT")) == nil {
		return fmt.Errorf("invalid tuner address or client")
	}
	first, e1 := strconv.Atoi(port)
	base, e2 := strconv.Atoi(external)
	platforms := tunerPlatforms[:1]
	if os.Getenv("MYDOUYIN_TUNER_SPLIT") == "1" {
		platforms = tunerPlatforms
	}
	if e1 != nil || e2 != nil || first < 1 || base < 1 || first > 65536-len(platforms) || base > 65536-len(platforms) {
		return fmt.Errorf("invalid tuner port range")
	}
	slots := make(chan struct{}, 2)
	muxes := map[int]*http.ServeMux{}
	var listeners []net.Listener
	for i, p := range platforms {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(first+i)))
		if err != nil {
			for _, l := range listeners {
				l.Close()
			}
			return err
		}
		listeners = append(listeners, ln)
		m := http.NewServeMux()
		s.television.registerTuner(m, p, net.JoinHostPort(public, strconv.Itoa(base+i)), slots)
		muxes[first+i] = m
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
		muxes[local.Port].ServeHTTP(w, r)
	})}
	s.tunerSrv = srv
	for _, ln := range listeners {
		go func() {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				s.log.Printf("tuner: %v", err)
			}
		}()
	}
	return nil
}
