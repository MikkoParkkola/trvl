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

// frontPage reports Google's Flights front page or its empty shell. Only a page
// without flight data can be one, and its title has to say so: a results page
// is titled with its route ("New York to Los Angeles | Google Flights"), and a
// changed layout must keep reading as a changed layout.
func frontPage(body []byte, data any) bool {
	if d, ok := data.([]any); ok && len(d) >= 4 {
		return false
	}
	m := pageTitle.FindSubmatch(body)
	if m == nil {
		return false
	}
	title := strings.TrimSpace(string(m[1]))
	return title == "Google Flights" || strings.HasPrefix(title, "Find Cheap Flights")
}

// pageFacts describes a 200 page that carried no flight data, so a log line
// shows what Google sent instead: size, and each data block's name, properties
// and kind of data. Never page text: a title can name the searched route
// (MIK-11488).
func pageFacts(body []byte) string {
	facts := []string{fmt.Sprintf("%d KB", len(body)/1024)}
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
