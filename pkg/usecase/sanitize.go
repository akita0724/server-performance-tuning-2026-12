package usecase

import (
	"regexp"
	"strings"
)

// 正規表現をコンパイルしてグローバル変数に保持することで、毎回コンパイルするコストを削減する
var htmlCharRegExp = regexp.MustCompile(`<[^>]+>`)
var htmlEntityRegExp = regexp.MustCompile(`&(amp|lt|gt|quot|#39);`)
var controlCharRegExp = regexp.MustCompile(`[\x00-\x1f\x7f]`)
var multiSpaceRegExp = regexp.MustCompile(`\s{2,}`)

// sanitizeText は、外部から取り込んだ文章 (説明文や表示名) を、画面に出せる形に整える。
// HTML タグ・文字参照・制御文字を取り除き、連続する空白を 1 つにまとめる。
func sanitizeText(s string) string {
	s = htmlCharRegExp.ReplaceAllString(s, "")
	s = htmlEntityRegExp.ReplaceAllString(s, "")
	s = controlCharRegExp.ReplaceAllString(s, "")
	s = multiSpaceRegExp.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func sanitizeListEpisodes(resp *ListEpisodesResponse) {
	for _, e := range resp.Episodes {
		e.DisplayName = sanitizeText(e.DisplayName)
		e.Description = sanitizeText(e.Description)
	}
	for _, s := range resp.Series {
		s.DisplayName = sanitizeText(s.DisplayName)
		s.Description = sanitizeText(s.Description)
	}
	for _, s := range resp.Seasons {
		s.DisplayName = sanitizeText(s.DisplayName)
	}
}
