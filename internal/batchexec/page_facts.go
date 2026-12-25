package batchexec

import (
	"fmt"
	"regexp"
	"strings"
)

// pageBlock matches the opening of any AF_initDataCallback block: its key, the
// properties between key and data (hash, isError), and the data's first
// character.
var pageBlock = regexp.MustCompile(`AF_initDataCallback\(\{\s*key:\s?'(ds:\d{1,3})',([\w\s:',]{0,80}?)\s*data:\s*(\S)`)

// pageTitle is the page's own title, a fixed text on Google's pages.
var pageTitle = regexp.MustCompile(`<title[^>]*>([^<]{0,60})`)

// pageFacts describes a 200 page that carried no flight data, so a log line
// shows what Google sent instead: size, title, and each data block's name,
// properties and kind of data. Never the data itself (MIK-11488).
func pageFacts(body []byte) string {
	facts := []string{fmt.Sprintf("%d KB", len(body)/1024)}
	if m := pageTitle.FindSubmatch(body); m != nil {
		facts = append(facts, fmt.Sprintf("title %q", m[1]))
	}
	blocks := pageBlock.FindAllSubmatch(body, 20)
	if len(blocks) == 0 {
		return strings.Join(append(facts, "no data blocks"), "; ")
	}
	for _, b := range blocks {
		kind := "other"
		switch b[3][0] {
		case '[':
			kind = "list"
		case 'n':
			kind = "null"
		case '{':
			kind = "object"
		}
		facts = append(facts, fmt.Sprintf("%s (%s) %s", b[1], strings.Trim(strings.Join(strings.Fields(string(b[2])), " "), " ,"), kind))
	}
	return strings.Join(facts, "; ")
}
