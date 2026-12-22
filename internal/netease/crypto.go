package netease

import (
	"crypto/aes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var eapiKey = []byte("e82ckenh8dichen8")

// EapiEncrypt 使用标准 AES-128-ECB + PKCS7 对网易云 EAPI 请求载荷进行加密，返回大写十六进制字符串。
func EapiEncrypt(apiPath string, payload map[string]any) (string, error) {
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	digestSum := md5.Sum([]byte("nobody" + apiPath + "use" + string(rawJSON) + "md5forencrypt"))
	digestHex := hex.EncodeToString(digestSum[:])
	plain := []byte(apiPath + "-36cd479b6b5-" + string(rawJSON) + "-36cd479b6b5-" + digestHex)
	padded := pkcs7Pad(plain, aes.BlockSize)

	block, err := aes.NewCipher(eapiKey)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], padded[i:i+aes.BlockSize])
	}
	return strings.ToUpper(hex.EncodeToString(out)), nil
}

func pkcs7Pad(src []byte, blockSize int) []byte {
	padLen := blockSize - (len(src) % blockSize)
	out := make([]byte, len(src)+padLen)
	copy(out, src)
	for i := len(src); i < len(out); i++ {
		out[i] = byte(padLen)
	}
	return out
}

var (
	metaTagRe    = regexp.MustCompile(`(?i)^\[(ti|ar|al|by|offset|re|ve|length|id|hash|sign|total|kana):`)
	timeTagRe    = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	pureDecorRe  = regexp.MustCompile(`^[~\-_·•.*…\s]+$`)
	multiSpaceRe = regexp.MustCompile(`\s+`)
)

type rawLyricLine struct {
	timeMs int
	text   string
}

func parseLrcLines(raw string) []rawLyricLine {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")
	out := make([]rawLyricLine, 0, len(lines))

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if metaTagRe.MatchString(line) {
			continue
		}
		// 跳过网易云 JSON 创作者信息行。
		if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
			continue
		}
		idxs := timeTagRe.FindAllStringSubmatchIndex(line, -1)
		if len(idxs) == 0 {
			continue
		}
		lastEnd := 0
		times := make([]int, 0, len(idxs))
		for _, m := range idxs {
			minVal, _ := strconv.Atoi(line[m[2]:m[3]])
			secVal, _ := strconv.Atoi(line[m[4]:m[5]])
			msVal := 0
			if m[6] >= 0 && m[7] > m[6] {
				frac := line[m[6]:m[7]]
				switch len(frac) {
				case 1:
					v, _ := strconv.Atoi(frac)
					msVal = v * 100
				case 2:
					v, _ := strconv.Atoi(frac)
					msVal = v * 10
				default:
					v, _ := strconv.Atoi(frac[:3])
					msVal = v
				}
			}
			times = append(times, minVal*60000+secVal*1000+msVal)
			lastEnd = m[1]
		}
		text := strings.TrimSpace(multiSpaceRe.ReplaceAllString(line[lastEnd:], " "))
		if text == "" || pureDecorRe.MatchString(text) {
			continue
		}
		for _, ts := range times {
			// 与原版网易云一致：保留作词/作曲/编曲/制作人等常规前奏行，仅过滤 metaTag、JSON 与纯装饰符号行。
			out = append(out, rawLyricLine{timeMs: ts, text: text})
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		return out[i].timeMs < out[j].timeMs
	})
	return out
}

// ParseLyrics 解析原词与翻译歌词，并按 ±150ms 容差对齐中文译文。
func ParseLyrics(lrc, tlyric string) []LyricLine {
	orig := parseLrcLines(lrc)
	if len(orig) == 0 {
		return nil
	}
	trans := parseLrcLines(tlyric)
	out := make([]LyricLine, 0, len(orig))
	tIdx := 0

	for _, item := range orig {
		tr := ""
		if len(trans) > 0 {
			for tIdx < len(trans) && trans[tIdx].timeMs < item.timeMs-150 {
				tIdx++
			}
			if tIdx < len(trans) && absInt(trans[tIdx].timeMs-item.timeMs) <= 150 {
				cand := trans[tIdx].text
				if cand != "" && cand != item.text && cand != "//" {
					tr = cand
				}
			}
		}
		out = append(out, LyricLine{
			TimeMs: item.timeMs,
			Text:   item.text,
			Trans:  tr,
		})
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// NormalizeImageURL 规范化网易云封面/头像 URL 并附加尺寸参数。
func NormalizeImageURL(raw string, size int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	} else if strings.HasPrefix(s, "http://") {
		s = "https://" + strings.TrimPrefix(s, "http://")
	}
	if size <= 0 || strings.Contains(s, "param=") {
		return s
	}
	sep := "?"
	if strings.Contains(s, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%sparam=%dy%d", s, sep, size, size)
}
