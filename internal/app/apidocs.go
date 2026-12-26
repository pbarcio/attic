package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

// The reference: what every address is for that a program can use, in the form everybody knows (OpenAPI 3.1). The website shows
// it under Help, and Swagger, Postman and the like can read it at /api/openapi.json.
//
// TestReference asks every one of these addresses for real, and compares what is written here with what goes in and comes out.

// op is one address. Fields are written as "name! kind What it is = example": with the ! it is always there, and the example is JSON.
type op struct {
	id, call, title, about string
	in                     []string // after the ? and in the path
	body                   []string // as JSON
	bytes                  string   // or something else than JSON: what
	answer                 []string // JSON
	file                   string   // or a file, of this kind
	errors                 string   // the words it can say, except those everybody says
}

type opGroup struct {
	title, about string
	ops          []op
}

const (
	inSpace = `space! space Where: your files, the folder everybody shares, or something [another person shares](#sharedWith) with you = "mine"`
	inPath  = `path! string The way from there = "Reports/2026.pdf"`
	pageIn  = `path! string The page, with its .md = "Documents/House/Garden.md"`
	linkIn  = `token! string What is after /s/ in the link = "k3v9…"`
	idIn    = `id! string Its id = "`
	upIn    = `id! string What the beginning answered = "9f86d081884c7d659a2f"`
)

// kinds of things that are in several places
var schemas = []struct {
	name, about string
	fields      []string
}{
	{"Thing", "Where a file or folder is.", []string{`space! space Whose files = "mine"`, `path! string The way from there; empty is the top = "Reports/2026.pdf"`}},
	{"Item", "A file or folder.", []string{`space! space Whose files = "mine"`, `path! string Where it is = "Reports/2026.pdf"`, `name! string Its name = "2026.pdf"`, `folder boolean It is a folder`, `size! bytes How large it is; 0 for a folder = 482113`, `time! time When it was changed = 1766620800`,
		`star boolean It is a favorite`, `at time When it came to Attic`, `versions integer How many earlier versions there are`, `links integer In how many of your share links it is`, `icon string The emoji of a page`, `by string Whose it is, if another person shares it with you = "Kim"`, `look boolean Then: you may look at it, but not change it`, `root boolean And: it is the very thing that is shared`, `people integer With how many people you share it`}},
	{"SharedByYou", "Something you share with certain people.", []string{`id! integer Its id = 7`, `space! space Always mine = "mine"`, `path! string Where it is = "House"`, `name! string Its name = "House"`, `folder! boolean It is a folder = true`, `gone! boolean It isn’t there any more = false`, `people! []Member With whom`}},
	{"Member", "Somebody with whom something is shared.", []string{`id! integer Their number = 2`, `name! string Their name = "Kim"`, `change! boolean They may change it, and not only look at it = true`}},
	{"Neighbor", "Somebody else who lives here.", []string{`id! integer Their number = 2`, `name! string Their name = "Kim"`}},
	{"Version", "An earlier version of a file.", []string{`id! string Its id = "5f1c2a9b7e4d"`, `size! bytes How large it is = 480021`, `time! time When that version was written = 1766534400`, `at! time When another one took its place = 1766620800`, `by! string Whose version took its place, or a page’s writer = "Sam"`}},
	{"Trashed", "Something in the trash.", []string{`id! string Its id = "0c5a1f3e9b27"`, `space! space Whose trash = "mine"`, `path! string Where it was = "Reports/2024.pdf"`, `name! string Its name = "2024.pdf"`, `folder! boolean It is a folder = false`, `size! bytes How large it is = 120034`, `at! time When it was thrown away = 1766620800`, `by! string Who threw it away = "Sam"`, `until! time When it is deleted for good = 1769212800`}},
	{"BrokenPage", "A page with links that lead nowhere.", []string{`space! space Whose page = "mine"`, `path! string Where it is = "Documents/House.md"`, `icon string Its emoji = "🌱"`, `missing! []string What its links point to and isn’t there = ["Documents/House/Cellar.md"]`}},
	{"PageItem", "A page in the list, or a folder with pages in it.", []string{`space! space Whose pages = "mine"`, `path! string Where it is = "Documents/House/Garden.md"`, `folder boolean It is a folder: a collection, or what belongs to a page`, `beside boolean There is a folder of its name beside it, with pages below it or its pictures`, `icon string Its emoji = "🌱"`, `time time When it was changed = 1766620800`, `pos integer Its place in the list, if somebody has put it there`, `tags []string Its tags = ["garden"]`, `props object Its other properties, if it has any: each a string, or a list of them = {"status": "open", "due": "2027-03-01"}`, `by string Whose it is, if another person shares it with you = "Kim"`, `look boolean Then: you may look at it, but not change it`, `root boolean And: it is the very thing that is shared`, `people integer With how many people you share it`}},
	{"Comment", "Something said about a page.", []string{`id! integer Its id = 31`, `parent integer The comment it answers; without it, it begins a conversation`, `by! string Who said it = "Sam"`, `me boolean That was you = true`, `guest boolean It came through a share link`, `via string The key it was written with`, `text! string What was said = "Is that still so?"`,
		`quote string The words it is about, as they stand on the page and without any signs of Markdown; without it, it is about all of the page = "Plant the tomatoes"`, `before string A few letters in front of them, to find the right place`, `after string A few letters after them = "."`, `spot integer Roughly how many letters into the page they are`, `done time When it was called done`, `doneBy string By whom`, `created! time When it was said = 1766620800`, `edited time When it was changed`}},
	{"OpenComment", "A conversation that isn’t done yet.", []string{`id! integer Its id = 31`, `space! space Whose page = "mine"`, `path! string The page = "Documents/House/Garden.md"`, `icon string The emoji of the page = "🌱"`, `by! string Who began it = "Sam"`, `me boolean That was you = true`, `guest boolean It came through a share link`, `text! string What was said = "Is that still so?"`, `quote string The words it is about = "Plant the tomatoes"`, `created! time When it was said = 1766620800`, `replies! integer How many answers there are = 0`, `latest! time When something was last said = 1766620800`}},
	{"PassageNow", "What a comment is about by now.", []string{`id! integer The comment = 31`, `quote! string The words as they are now = "Plant the tomatoes and beans"`, `before string Up to 100 letters in front of them`, `after string Up to 100 letters after them = "."`, `spot integer Roughly how many letters into the page they are`}},
	{"Found", "A page in which the words were found.", []string{`space! space Whose page = "mine"`, `path! string Where it is = "Documents/House/Garden.md"`, `name! string The name of its file = "Garden.md"`, `icon! string Its emoji, or empty = "🌱"`, `time! time When it was changed = 1766620800`, `text! string A passage around the words. They stand between the signs U+0002 and U+0003 = "… the \u0002tomatoes\u0003 want lime …"`, `tags []string Its tags = ["garden"]`}},
	{"FoundFile", "A file in which the words were found.", []string{`space! space Whose file = "mine"`, `path! string Where it is = "Bills/Electricity.pdf"`, `name! string Its name = "Electricity.pdf"`, `size! bytes How large it is = 482113`, `time! time When it was changed = 1766620800`, `text! string A passage around the words. They stand between the signs U+0002 and U+0003 = "… your \u0002meter\u0003 reading is due …"`, `page integer The page or slide it is on, if there are several = 2`, `by string Whose it is, if another person shares it with you = "Kim"`, `look boolean Then: you may look at it, but not change it`, `root boolean Then: it is the very thing that is shared, and not in it`}},
	{"Task", "An item of a checklist that isn’t done.", []string{`space! space Whose page = "mine"`, `path! string The page = "Documents/House/Garden.md"`, `icon string The emoji of the page = "🌱"`, `n! integer Which one of the page, from 0; also the ones that are done count = 2`, `text! string What it says = "Water the plants 2027-03-01"`, `under string The heading above it = "In spring"`, `due string The date in it = "2027-03-01"`}},
	{"TaskPage", "A page with items that aren’t done.", []string{`space! space Whose page = "mine"`, `path! string The page = "Documents/House/Garden.md"`, `icon string Its emoji = "🌱"`, `time! time When it was changed = 1766620800`, `open! integer How many aren’t done = 3`, `all! integer How many there are = 7`}},
	{"Tag", "A tag, or something a property says.", []string{`value! string The word itself = "garden"`, `pages! integer How many pages have it = 4`}},
	{"PageProperty", "A property some pages have.", []string{`name! string What it is called = "status"`, `pages! integer How many pages have it = 6`, `list boolean It is a list of words = true`, `values! []Tag What it says, the most frequent first; up to 100`}},
	{"Share", "A share link.", []string{`id! integer Its id = 12`, `kind! string files, request (others send you something) or sealed (encrypted in the browser) = "files"`, `title! string What it is called = "Holiday photos"`, `message! string A few words for whoever opens it = ""`, `link! string The link itself = "https://attic.example.com/s/k3v9…"`, `password! boolean It has a password = true`, `expires! time When it ends; 0 is never = 1769212800`,
		`maxViews! integer How often it can be opened; 0 is as often as one likes = 0`, `views! integer How often it was opened = 3`, `downloads! integer How often something was downloaded = 1`, `notify! boolean Tell me when it is used = false`, `comments! boolean Whoever has it can comment on pages = false`, `writing! boolean Whoever has it can write on pages = false`, `off! boolean It is paused = false`, `over! boolean It doesn’t work any more, or is paused = false`, `created! time When it was made = 1766620800`, `seen! time When it was last opened; 0 is never = 1766707200`,
		`items []SharedItem What it leads to (kind files)`, `to Thing Where what others send goes (kind request)`, `maxFiles integer How many files may come (kind request)`, `maxBytes bytes How much may come (kind request)`, `files integer How many files came, or are in it (kinds request and sealed)`, `bytes bytes How large they are`}},
	{"SharedItem", "What a link leads to.", []string{`space! space Whose files = "mine"`, `path! string Where it is = "Photos/Holiday"`, `name! string Its name = "Holiday"`, `folder! boolean It is a folder = true`, `gone! boolean It isn’t there any more = false`}},
	{"Short", "A short link.", []string{`id! integer Its id = 4`, `code! string What is after the / = "x7kp2"`, `named! boolean Somebody has chosen it = false`, `url! string Where it leads = "https://example.org/a/very/long/address"`, `share integer The share link it leads to, if it is one of yours`, `title! string Only you see it = "The long one"`, `expires! time When it ends; 0 is never = 0`, `off! boolean It is paused = false`, `opens! integer How often it was opened = 9`, `seen! time When it was last opened; 0 is never = 1766707200`, `created! time When it was made = 1766620800`, `link! string The link itself = "https://attic.example.com/x7kp2"`, `over! boolean It doesn’t work any more, or is paused = false`}},
	{"SharedThing", "What whoever has a link sees of a file or folder.", []string{`item integer Its number, for the other addresses = 7`, `path! string The way inside of it; empty is the thing itself = ""`, `name! string Its name = "Holiday"`, `folder! boolean It is a folder = true`, `size! bytes How large it is = 9216000`, `time! time When it was changed = 1766620800`}},
}

var opGroups = []opGroup{
	{"Files", "Looking at files, fetching them and putting them in.", []op{
		{id: "listFiles", call: "GET /api/files", title: "What is in a folder", about: "On top of the shared folder are also the things other people share with you. Each has a space of its own, such as with-7.", in: []string{inSpace, `path string The folder; nothing is the top = "Reports"`}, answer: []string{`items! []Item What is in it, in no particular order`, `by string Whose folder it is, if another person shares it with you = "Kim"`, `look boolean Then: whether you may only look at it = false`, `root boolean Then: it is the very thing that is shared, and not in it = false`, `people []string The names of everybody with whom you share it, or a folder it is in = ["Kim"]`, `mine string Where it is in your own files, if you asked for something of yours by the name others have for it = "Family/House"`}},
		{id: "sharedWith", call: "GET /api/with", title: "What certain people share with each other", about: "A person can share a file, a folder or a page with others who live here. For them it is a space of its own, named with- and a number, with nothing in it but that one thing. Its paths begin with the name of the thing, or with Documents if it is a page or a folder with pages. Only people can share something, on the website; a key can do there what its person may.", answer: []string{`with! []Item What others share with you`, `mine! []SharedByYou What you share`, `people! []Neighbor Who else lives here`}},
		{id: "getFile", call: "GET /api/raw", title: "A file itself", about: "Parts of it too, with the header Range. What a browser can’t show safely always comes as a download.", in: []string{inSpace, inPath, `download string 1 makes a browser save it`, `text string 1 sends it as plain text, whatever it is`}, file: "application/octet-stream", errors: "folder"},
		{id: "putFile", call: "PUT /api/raw", title: "Write a file in one go", about: "The body is the file. Nobody sees it before all of it has arrived. For files larger than 100 MB, or a connection that breaks, send it [in pieces](#beginUpload).",
			in: []string{inSpace, `path! string Where it goes, with its name = "Scans/scan.pdf"`, `how string What to do if there is one of that name: ask (nothing, that is an error), replace (it stays as an earlier version) or both (the new one gets a number) = "replace"`, `folders string 1 makes the folders on the way if they aren’t there = "1"`, `time time When the file was last changed; nothing is now`}, bytes: "The file", answer: []string{`path! string Where it is now = "Scans/scan.pdf"`, `size! bytes How much has arrived = 48211`}, errors: "exists name quota full broken"},
		{id: "newFolder", call: "POST /api/folders", title: "Make a folder", body: []string{inSpace, `path! string The folder it goes into; empty is the top = "Reports"`, `name! string Its name = "2027"`}, answer: []string{`path! string Where it is = "Reports/2027"`}, errors: "exists name"},
		{id: "moveFiles", call: "POST /api/move", title: "Move, or give another name", about: "Links, favorites and links between pages go along.", body: []string{`items! []Thing What, up to 1000`, `to! Thing The folder it goes into = {"space": "mine", "path": "Archive"}`, `name string Another name; then only one thing can be in items`}, answer: []string{`paths! []string Where they are now = ["Archive/2026.pdf"]`}, errors: "exists name inside quota full owner"},
		{id: "copyFiles", call: "POST /api/copy", title: "Copy", body: []string{`items! []Thing What, up to 1000`, `to! Thing The folder it goes into = {"space": "shared", "path": ""}`}, answer: []string{`paths! []string Where the copies are = ["2026.pdf"]`}, errors: "inside quota full"},
		{id: "thumbnail", call: "GET /api/thumb", title: "A small picture of a picture or a PDF", in: []string{inSpace, inPath, `large string 1 for one that fills a screen`, `v string Anything: then the answer may be kept for a week`}, file: "image/webp", errors: "nopicture folder"},
		{id: "zip", call: "GET /api/zip", title: "Files and folders as one ZIP", about: "It is made while it is sent, so nobody knows beforehand how large it gets.", in: []string{inSpace, `path! []string What; it can be there several times = "Reports"`}, file: "application/zip"},
		{id: "fileText", call: "GET /api/text", title: "The words in a file", about: "What Attic has read in a PDF, a scan, a picture, an office file or a text file: at most one megabyte, without how it looks. Between two pages is the sign U+000C.", in: []string{inSpace, inPath}, answer: []string{`text! string The words = "Your meter reading is due"`, `state! string read, soon (it hasn’t come to it yet) or never (it doesn’t read this kind, or the file is damaged or locked) = "read"`, `pages integer How many pages a PDF has = 2`, `seen boolean Some of it was read from a picture, so there may be mistakes in it`}, errors: "folder"},
		{id: "searchFiles", call: "GET /api/search", title: "Find files and folders by their name", about: "Up to 200. Capital letters and accents make no difference. For what is written in pages and files see [searchPages](#searchPages).", in: []string{`q! string A few words; parts of words are enough = "invoice 2026"`}, answer: []string{`items! []Item What was found`}},
		{id: "recentFiles", call: "GET /api/recent", title: "What came last", about: "Pages are in it, the pictures and files in them aren’t.", answer: []string{`items! []Item Up to 60 files, the last one first`}},
		{id: "favorites", call: "GET /api/favorites", title: "Your favorites", answer: []string{`items! []Item Folders first`}},
	}},
	{"Large files, in pieces", "For files of many gigabytes, or a connection that breaks. An upload that was interrupted goes on where it stopped, for a week: begin it again with the same words, and the answer says how far it is.", []op{
		{id: "beginUpload", call: "POST /api/uploads", title: "Announce a file", body: []string{inSpace, `path string The folder it goes into, which has to be there. Nothing is the top = "Films"`, `folder string Folders below it, which are made if they aren’t there = "2026/Summer"`, `name! string Its name = "film.mp4"`, `size! bytes How large it is, exactly = 48211337`, `time time When it was last changed = 1766620800`, `how string What to do if there is one of that name: ask, replace or both = "ask"`}, answer: []string{`id! string For the next steps = "9f86d081884c7d659a2f"`, `at! bytes How much is there already = 0`, `piece! bytes How large a piece may be = 16777216`}, errors: "exists name quota full"},
		{id: "uploadState", call: "GET /api/uploads/{id}", title: "How far it is", in: []string{upIn}, answer: []string{`at! bytes How much is there = 16777216`, `size! bytes How much was announced = 48211337`, `piece! bytes How large a piece may be = 16777216`}},
		{id: "sendPiece", call: "PUT /api/uploads/{id}", title: "Send a piece", about: "One after the other. Put its SHA-256 (hexadecimal) into the header X-Piece-Sha256, and Attic notices when something was damaged on the way.", in: []string{upIn, `at! bytes Where in the file it begins = 0`}, bytes: "The piece", answer: []string{`at! bytes How much is there now = 16777216`}, errors: "offset busy broken size"},
		{id: "finishUpload", call: "POST /api/uploads/{id}/done", title: "All of it is there", about: "Now it becomes a file. If the answer got lost, ask again: for an hour it is the same.", in: []string{upIn}, answer: []string{`space! space In which space = "mine"`, `path! string Where it is = "Films/2026/Summer/film.mp4"`}, errors: "offset exists busy"},
		{id: "cancelUpload", call: "DELETE /api/uploads/{id}", title: "Never mind", in: []string{upIn}, errors: "busy"},
	}},
	{"Trash and versions", "What is deleted stays for 30 days, and what is replaced stays as an earlier version. A key can’t delete anything for good.", []op{
		{id: "trashFiles", call: "POST /api/trash", title: "Throw away", body: []string{`items! []Thing What, up to 1000`}, answer: []string{`ids! []string For bringing them back = ["0c5a1f3e9b27"]`}, errors: "all owner"},
		{id: "listTrash", call: "GET /api/trash", title: "What is in the trash", answer: []string{`items! []Trashed Up to 1000, the last one first`}},
		{id: "restoreTrash", call: "POST /api/trash/restore", title: "Bring back", body: []string{`ids! []string Which = ["0c5a1f3e9b27"]`}, answer: []string{`paths! []string Where they are = ["Reports/2024.pdf"]`}},
		{id: "listVersions", call: "GET /api/versions", title: "Earlier versions of a file or page", in: []string{inSpace, inPath}, answer: []string{`items! []Version The last one first`}},
		{id: "getVersion", call: "GET /api/versions/{id}", title: "An earlier version itself", in: []string{idIn + `5f1c2a9b7e4d"`, `download string 1 makes a browser save it`, `text string 1 sends it as plain text`}, file: "application/octet-stream"},
		{id: "restoreVersion", call: "POST /api/versions/{id}/restore", title: "Make it the file again", about: "What is there now becomes an earlier version.", in: []string{idIn + `5f1c2a9b7e4d"`}},
	}},
	{"Documents", "A page is a Markdown file in the folder Documents, so everything above works for pages too. These addresses do what the editor does: they keep the history, and notice when somebody else has written. Pages below a page are in a folder of its name beside it.", []op{
		{id: "listTags", call: "GET /api/tags", title: "Tags and properties", about: "Of all your pages and the shared ones. They stand at the beginning of the file of a page, between two lines of ---, one on each line: `tags: [garden, spring]`, `status: open`.", answer: []string{`tags! []Tag All tags, the most frequent first`, `props! []PageProperty All other properties`}},
		{id: "changeTag", call: "PUT /api/tags", title: "Rename a tag", about: "On all pages that have it. If the other one is there already, they become one.", body: []string{`from! string The tag = "garden"`, `to! string What it is called from now on. Empty: it is taken off all pages = "outside"`}, answer: []string{`pages! integer How many pages were changed = 4`}, errors: "long quota full"},
		{id: "listPages", call: "GET /api/pages", title: "All pages", answer: []string{`items! []PageItem Pages and the folders they are in`}},
		{id: "brokenLinks", call: "GET /api/pages/broken", title: "Links that lead nowhere", about: "Pages with links to pages, files or pictures that aren’t there.", answer: []string{`items! []BrokenPage The pages, up to 500`}},
		{id: "readPage", call: "GET /api/page", title: "Read a page", in: []string{inSpace, pageIn}, answer: []string{`text! string The page in Markdown = "Plant the tomatoes.\n"`, `rev! string Which state it is; savePage wants it = "5891b5b522d5df086d0f"`, `time! time When it was changed = 1766620800`, `size! bytes How large it is = 20`, `star! boolean It is a favorite = false`, `versions! integer How many earlier versions there are = 2`, `links! integer In how many of your share links it is = 0`, `comments! integer How many comments on it aren’t done yet = 1`, `from! []Thing The pages that link to it = [{"space": "mine", "path": "Documents/House.md"}]`, `tags! []string Its tags = ["garden"]`, `props! object Its other properties: each a string, or a list of them = {"status": "open", "due": "2027-03-01"}`, `by string Whose page it is, if another person shares it with you = "Kim"`, `look boolean Then: you may look at it, but not change it`, `root boolean Then: it is the very thing that is shared, and not in it`, `people []string The names of everybody with whom you share it, or a folder it is in = ["Kim"]`, `mine string Where it is in your own files, if you asked for something of yours by the name others have for it = "Family/House"`}, errors: "nopage big folder"},
		{id: "newPage", call: "POST /api/pages", title: "Make a page", about: "If there is one of that title, the new one gets a number.", body: []string{inSpace, `dir! string The folder: Documents, or one in it. Documents/House puts it below the page House = "Documents/House"`, `title! string Its title, which is also the name of its file = "Garden"`, `text string The page in Markdown, without the title = "Plant the tomatoes.\n"`, `time time When it was written, for pages from elsewhere`}, answer: []string{`path! string Where it is = "Documents/House/Garden.md"`, `rev! string Which state it is = "5891b5b522d5df086d0f"`}, errors: "name quota full big"},
		{id: "savePage", call: "PUT /api/page", title: "Write a page anew", about: "All of its text at once. What was there before stays in its history. If the page is something else than base by now, somebody has written in the meantime: the answer is 409, and nothing was written. Read it again and decide.", body: []string{inSpace, pageIn, `text! string All of the page in Markdown = "Plant the tomatoes and the beans.\n"`, `base! string The rev you read before = "5891b5b522d5df086d0f"`, `keep boolean Always keep what was there as an earlier version. Without it, what the same key writes within a few minutes counts as one version`, `time time When it was written, for pages from elsewhere`}, answer: []string{`rev! string Which state it is now = "e258d248fda94c637536"`, `time! time When it was changed = 1766620800`}, errors: "changed nopage quota full big folder"},
		{id: "setProperties", call: "PUT /api/page/props", title: "Change tags and properties", about: "Only what you send is changed, and the text of the page stays as it is. Nobody has to know a rev for it.", body: []string{inSpace, pageIn, `tags []string All tags it has from now on = ["garden"]`, `add []string Tags it gets, besides the ones it has = ["spring"]`, `remove []string Tags that are taken away = ["winter"]`, `props object Properties by their names: a string, a number, true or false, a list of strings, or null to take one away = {"status": "done", "due": "2027-03-01", "place": null}`}, answer: []string{`rev! string Which state the page is now = "5891b5b522d5df086d0f"`, `time! time When it was changed = 1766620800`, `tags! []string The tags it has now = ["garden", "spring"]`, `props! object The other properties it has now = {"status": "done", "due": "2027-03-01"}`}, errors: "nopage folder long fixed quota full big"},
		{id: "movePage", call: "POST /api/pages/move", title: "Another title, or another place", about: "Pages below it and links to it go along.", body: []string{inSpace, pageIn, `title string The new title = "Vegetable garden"`, `to Thing The folder it goes into; nothing leaves it where it is`}, answer: []string{`path! string Where it is now = "Documents/House/Vegetable garden.md"`, `text! string The page, in which links may have changed = "Plant the tomatoes.\n"`, `rev! string Which state it is = "5891b5b522d5df086d0f"`}, errors: "exists inside name nopage owner"},
		{id: "trashPage", call: "POST /api/pages/trash", title: "Throw a page away", about: "With the pages below it.", body: []string{inSpace, pageIn}, answer: []string{`ids! []string For bringing it back = ["0c5a1f3e9b27"]`}, errors: "all owner"},
		{id: "orderPages", call: "PUT /api/pages/order", title: "Put the list in order", body: []string{inSpace, `dir! string The folder = "Documents/House"`, `names! []string The names in it as they should stand, pages without .md = ["Garden", "Heating"]`}},
		{id: "searchPages", call: "GET /api/inside", title: "Search in what is written", about: "Up to 50 pages and 30 files, the best ones first. Attic reads PDFs, scans, pictures, office files and text, a little while after they have come; [fileText](#fileText) says how far it is with one.\n\nTags and properties can be asked for, too: `tag:garden` or `#garden`, `status:open`, `due:<2027-03-01`, `cost:>100`, `\"two words\":yes`, `due:*` for all pages that have it. With a `-` in front it is the pages where it isn’t so. If there are no other words, it is up to 200 pages, the latest first. Files have no tags, so with one of these only pages are found.", in: []string{`q! string A few words; the beginnings of words are enough = "tomatoes tag:garden"`}, answer: []string{`items! []Found Pages in which all words are`, `files! []FoundFile Other files in which they are`}},
	}},
	{"Comments", "What people say about a page, or a passage of it. It is not in the file: a page stays what its writers have written. A comment finds its words again when the page has changed.", []op{
		{id: "listTasks", call: "GET /api/tasks", title: "What is to do", about: "The items of all checklists that aren’t done, up to 2,000: first those with a date in them, then page by page, the page that was changed last first. Templates aren’t looked at.", in: []string{`before string Only those with a date before this one = "2027-03-08"`}, answer: []string{`items! []Task The items`, `pages []TaskPage The pages they are on; not with before`, `more boolean There are more`}},
		{id: "tickTask", call: "PUT /api/tasks", title: "Tick a box", about: "As if somebody had pressed it on the page. Whoever has the page open sees it.", body: []string{inSpace, pageIn, `text! string What it says, as in the list = "Water the plants 2027-03-01"`, `n integer Which one of the page; needed if two say the same = 2`, `done boolean It is done; without it, it isn’t = true`}, answer: []string{`n! integer Which one it is now = 2`, `rev! string Which state the page is = "5891b5b522d5df086d0f"`}, errors: "taskgone nopage folder"},
		{id: "newTask", call: "POST /api/tasks", title: "Write down something to do", about: "At the end of a page. Without one it is “To do”, which is made if it isn’t there.", body: []string{inSpace, `path string The page = "Documents/To do.md"`, `text! string What is to do, in one line = "Buy seeds"`, `due string Until when = "2027-03-01"`}, answer: []string{`path! string The page = "Documents/To do.md"`, `n! integer Which one of the page it is = 0`, `rev! string Which state the page is = "5891b5b522d5df086d0f"`}, errors: "long nopage quota full"},
		{id: "listComments", call: "GET /api/comments", title: "What was said about a page", in: []string{inSpace, pageIn}, answer: []string{`items! []Comment All of it, the first one first. Answers have the id of what they answer in parent`}},
		{id: "openComments", call: "GET /api/comments/open", title: "What isn’t done yet", about: "On all pages.", answer: []string{`items! []OpenComment Up to 500, the one with the latest answer first`}},
		{id: "newComment", call: "POST /api/comments", title: "Say something", about: "About some words of the page, about all of it, or as an answer. An answer opens again what was done.", body: []string{inSpace, pageIn, `text! string What you say, up to 5000 letters = "Is that still so?"`, `parent integer The comment it answers`, `quote string The words it is about, up to 1000 letters: exactly as one reads them, without signs of Markdown = "Plant the tomatoes"`, `before string Up to 100 letters in front of them, if the words are there more than once`, `after string Up to 100 letters after them`, `spot integer Roughly how many letters into the page they are`},
			answer: []string{`id! integer Its id = 31`, `parent integer The comment it answers`, `by! string Who said it = "Sam"`, `me boolean That was you = true`, `via string The key it was written with = "Backup script"`, `text! string What was said = "Is that still so?"`, `quote string The words it is about = "Plant the tomatoes"`, `before string In front of them`, `after string After them`, `spot integer Where they are`, `created! time When = 1766620800`}, errors: "nopage long big"},
		{id: "changeComment", call: "PUT /api/comments/{id}", title: "Say it differently, or call it done", about: "Only who has said something can change it. Everybody who can write on the page can call a conversation done, or open it again.", in: []string{`id! integer Its id = 31`}, body: []string{`text string What you say instead`, `done boolean Done, or not = true`},
			answer: []string{`id! integer Its id = 31`, `parent integer The comment it answers`, `by! string Who said it = "Sam"`, `me boolean That was you = true`, `guest boolean It came through a share link`, `via string The key it was written with`, `text! string What was said = "Is that still so?"`, `quote string The words it is about = "Plant the tomatoes"`, `before string In front of them`, `after string After them`, `spot integer Where they are`, `done time When it was called done = 1766620800`, `doneBy string By whom = "Sam"`, `created! time When = 1766620800`, `edited time When it was changed`}, errors: "owner long"},
		{id: "moveComments", call: "PUT /api/comments/places", title: "Say what they are about now", about: "For programs that change a page and know what became of the words. Nobody has to: Attic looks for them.", body: []string{inSpace, pageIn, `items! []PassageNow Which comments, and their words`}, errors: "long"},
		{id: "deleteComment", call: "DELETE /api/comments/{id}", title: "Delete a comment", about: "With the answers to it. Your own, and in your own files everybody’s.", in: []string{`id! integer Its id = 31`}, errors: "owner"},
	}},
	{"Share links", "Links that work for everybody who has them. Making them is something a key has to be allowed.", []op{
		{id: "listShares", call: "GET /api/shares", title: "Your links", answer: []string{`items! []Share The last one first`}},
		{id: "newShare", call: "POST /api/shares", title: "Make a link", about: "To files and folders (kind files), or a page on which others send you files (kind request).", body: []string{`kind! string files or request = "files"`, `items []Thing What it leads to, for kind files`, `to Thing The folder for what comes, for kind request`, `title string What it is called; needed for kind request = "Holiday photos"`, `message string A few words for whoever opens it`, `password string A password = "correct horse"`, `expires time When it ends; 0 is never = 1893456000`, `views integer How often it can be opened; 0 is as often as one likes`, `notify boolean Tell me when it is used`, `comments boolean Whoever has the link can comment on pages. They see what was said through the link, and the answers`, `writing boolean Whoever has the link can write on pages, together with everybody else who has them open`, `name string A link one can remember, attic.example.com/s/holiday. It needs a password`, `maxFiles integer How many files may come, for kind request; otherwise 1000`, `maxBytes bytes How much may come, for kind request; otherwise 50 GB`}, answer: []string{`id! integer Its id = 12`, `link! string The link = "https://attic.example.com/s/k3v9…"`}, errors: "all title linkname namepassword linktaken long owner"},
		{id: "changeShare", call: "PUT /api/shares/{id}", title: "Change a link", about: "Say all of it again: what is left out becomes empty. Only the password stays as it was if it isn’t there; an empty one takes it away.", in: []string{`id! integer Its id = 12`}, body: []string{`title! string What it is called = "Holiday photos"`, `message string A few words for whoever opens it`, `password string Another password`, `expires time When it ends; 0 is never = 1893456000`, `views integer How often it can be opened`, `notify boolean Tell me when it is used`, `comments boolean Whether whoever has it can comment on pages; without it that stays as it was`, `writing boolean Whether whoever has it can write on pages; without it that stays as it was`, `off boolean Pause it = false`, `maxFiles integer How many files may come, for kind request`, `maxBytes bytes How much may come, for kind request`}, errors: "namepassword shortpassword long"},
		{id: "endShare", call: "DELETE /api/shares/{id}", title: "End a link", in: []string{`id! integer Its id = 12`}},
		{id: "shareQR", call: "GET /api/shares/{id}/qr", title: "The link as a QR code", in: []string{`id! integer Its id = 12`}, file: "image/png"},
	}},
	{"Short links", "A short address for a long one. Where it leads can be changed later, also when it is printed somewhere already.", []op{
		{id: "listShorts", call: "GET /api/shorts", title: "Your short links", answer: []string{`items! []Short The last one first`}},
		{id: "newShort", call: "POST /api/shorts", title: "Make a short link", body: []string{`url! string Where it leads = "https://example.org/a/very/long/address"`, `name string What stands after the /, instead of random letters = "flyer"`, `title string Only you see it = "The long one"`, `expires time When it ends; 0 is never`, `off boolean Of no use here, but in changeShort`}, answer: []string{`id! integer Its id = 4`, `link! string The link = "https://attic.example.com/flyer"`}, errors: "url shortname linktaken namepassword shortsealed shortloop shortmany long"},
		{id: "changeShort", call: "PUT /api/shorts/{id}", title: "Change a short link", about: "Say all of it again, except the address: without url it goes on leading where it did.", in: []string{`id! integer Its id = 4`}, body: []string{`url string Where it leads from now on = "https://example.org/another/address"`, `name string Of no use here: what is printed goes on working`, `title string Only you see it = "The long one"`, `expires time When it ends; 0 is never`, `off boolean Pause it = false`}, errors: "url namepassword shortsealed shortloop long"},
		{id: "dropShort", call: "DELETE /api/shorts/{id}", title: "Delete a short link", in: []string{`id! integer Its id = 4`}},
		{id: "shortQR", call: "GET /api/shorts/{id}/qr", title: "The short link as a QR code", in: []string{`id! integer Its id = 4`}, file: "image/png"},
	}},
	{"For whoever has a link", "These need no key, only the link. Open it first: the answer sets a cookie, and the other addresses want it back (`curl -c jar -b jar`, `requests.Session()`). If share links have an address of their own, use that one.", []op{
		{id: "openLink", call: "POST /api/s/{token}", title: "Open a link", in: []string{linkIn}, body: []string{`password string If it has one = "correct horse"`}, answer: []string{`kind! string files, request or sealed = "files"`, `title! string What it is called = "Holiday photos"`, `message! string A few words = ""`, `by! string Whose link it is = "Sam"`, `expires! time When it ends; 0 is never = 1893456000`, `password! boolean It has a password = true`, `items []SharedThing What is in it (kind files). For kind sealed there is item, meta and size, all of it encrypted`, `comments boolean You can comment on pages (kind files) = false`, `writing boolean You can write on pages, in the browser (kind files) = false`, `maxFiles integer How many files may still come (kind request)`, `maxBytes bytes How much may still come (kind request)`}, errors: "link password wrong wait"},
		{id: "linkFiles", call: "GET /api/s/{token}/files", title: "What is in a shared folder", in: []string{linkIn, `item! integer Which one of the items = 7`, `path string A folder in it = "Day 1"`}, answer: []string{`items! []SharedThing What is in it, without item`}, errors: "password link"},
		{id: "linkFile", call: "GET /api/s/{token}/raw", title: "A shared file itself", in: []string{linkIn, `item! integer Which one of the items = 7`, `path string A file in it, if it is a folder = "Day 1/beach.jpg"`, `download string 1 counts as a download`, `text string 1 sends it as plain text`, `link string For a page: something it shows, as it stands in its text`}, file: "application/octet-stream", errors: "password link folder"},
		{id: "linkThumbnail", call: "GET /api/s/{token}/thumb", title: "A small picture of a shared file", in: []string{linkIn, `item! integer Which one of the items = 7`, `path string A file in it, if it is a folder = "Day 1/beach.jpg"`, `large string 1 for one that fills a screen`, `v string Anything: then the answer may be kept for a week`, `link string For a page: something it shows, as it stands in its text`}, file: "image/webp", errors: "password link nopicture"},
		{id: "linkZip", call: "GET /api/s/{token}/zip", title: "Everything, or one of the items, as a ZIP", in: []string{linkIn, `item integer Only this one; nothing is all of it`, `path string Only this folder in it`, `link string For a page: something it shows`}, file: "application/zip", errors: "password link"},
		{id: "linkSealed", call: "GET /api/s/{token}/sealed", title: "A sealed file, still encrypted", about: "What opens it is behind the # of the link, which no server ever sees. The website takes it apart in the browser.", in: []string{linkIn, `item! string Which one = "9f86d081884c7d659a2f"`}, file: "application/octet-stream", errors: "password link"},
		{id: "linkComments", call: "GET /api/s/{token}/comments", title: "What was said about a shared page", about: "If the link allows comments: the ones that came through it, and the answers.", in: []string{linkIn, `item! integer Which one of the items = 7`, `path string A page in it, if it is a folder = "Garden.md"`}, answer: []string{`items! []Comment The first one first`}, errors: "password link nopage"},
		{id: "linkComment", call: "POST /api/s/{token}/comments", title: "Say something about a shared page", in: []string{linkIn, `item! integer Which one of the items = 7`, `path string A page in it, if it is a folder = "Garden.md"`}, body: []string{`name string What you call yourself = "Alex"`, `text! string What you say, up to 5000 letters = "Is that still so?"`, `parent integer The comment it answers`, `quote string The words it is about, up to 1000 letters = "Plant the tomatoes"`, `before string Up to 100 letters in front of them`, `after string Up to 100 letters after them`, `spot integer Roughly how many letters into the page they are`},
			answer: []string{`id! integer Its id = 31`, `parent integer The comment it answers`, `by! string What you call yourself = "Alex"`, `me boolean That was you = true`, `guest boolean It came through the link = true`, `text! string What was said = "Is that still so?"`, `quote string The words it is about = "Plant the tomatoes"`, `before string In front of them`, `after string After them`, `spot integer Where they are`, `created! time When = 1766620800`}, errors: "password link nopage long big enough wait"},
		{id: "linkUnsay", call: "DELETE /api/s/{token}/comments/{id}", title: "Take back what you said", about: "Within twelve hours, in the same browser, and as long as nobody has answered.", in: []string{linkIn, `id! integer Its id = 31`}, errors: "password link"},
		{id: "linkBegin", call: "POST /api/s/{token}/uploads", title: "Send a file to somebody who asked for it", about: "Then as with your own [large files](#beginUpload). It never takes the place of another one.", in: []string{linkIn}, body: []string{`name! string Its name = "beach.jpg"`, `size! bytes How large it is, exactly = 2048113`, `time time When it was last changed`, `folder string Folders for it`, `from string Who sends it: it gets a folder of that name = "Alex"`}, answer: []string{`id! string For the next steps = "9f86d081884c7d659a2f"`, `at! bytes How much is there already = 0`, `piece! bytes How large a piece may be = 16777216`}, errors: "enough name password link"},
		{id: "linkState", call: "GET /api/s/{token}/uploads/{id}", title: "How far it is", in: []string{linkIn, upIn}, answer: []string{`at! bytes How much is there = 0`, `size! bytes How much was announced = 2048113`, `piece! bytes How large a piece may be = 16777216`}, errors: "password link"},
		{id: "linkPiece", call: "PUT /api/s/{token}/uploads/{id}", title: "Send a piece", in: []string{linkIn, upIn, `at! bytes Where in the file it begins = 0`}, bytes: "The piece", answer: []string{`at! bytes How much is there now = 2048113`}, errors: "offset busy broken size password link"},
		{id: "linkDone", call: "POST /api/s/{token}/uploads/{id}/done", title: "All of it is there", in: []string{linkIn, upIn}, answer: []string{`path string The name it got = "beach.jpg"`}, errors: "offset busy password link"},
		{id: "linkCancel", call: "DELETE /api/s/{token}/uploads/{id}", title: "Never mind", in: []string{linkIn, upIn}, errors: "busy password link"},
	}},
	{"You and the server", "Whose key it is, what this Attic can do, and what other programs want to know.", []op{
		{id: "me", call: "GET /api/me", title: "Whose key it is, and how much room there is", answer: []string{`name! string Your name = "Sam"`, `role! string owner or person = "owner"`, `used! bytes What your files take, with trash and earlier versions = 73400320`, `quota! bytes How much you may use; 0 is as much as there is = 0`, `free! bytes How much is free on the disk = 812000000000`, `servers! boolean You can open other servers on the website = true`, `backupLate! boolean For an owner: the backup is set up, and is more than a day behind = false`, `ntfy! string The notification service = "https://ntfy.sh"`, `topic! string Always empty for a key = ""`, `fresh! boolean Only for the website = false`}},
		{id: "status", call: "GET /api/status", title: "What this Attic can do", about: "Needs no key.", answer: []string{`setup! boolean Nobody lives here yet = false`, `signedIn! boolean A key came along, and it works = true`, `passkeys! boolean One can sign in with passkeys = true`, `provider string The name of the sign-in service, if there is one = "Pocket ID"`, `app! integer Which app for phones fits = 1`, `version string The version, for whoever is signed in = "20261225-1a2b3c4"`, `demo integer It is a demo, and forgets everything after so many hours`}},
		{id: "health", call: "GET /api/health", title: "Is it running?", about: "For a monitor or a proxy. Needs no key."},
		{id: "openapi", call: "GET /api/openapi.json", title: "This reference as a file", about: "OpenAPI 3.1, for Swagger, Postman, or a program that writes a client. Needs no key.", answer: []string{`openapi! string The version of the format = "3.1.0"`, `jsonSchemaDialect string Which rules the schemas follow`, `info object What it is`, `servers []object Where`, `tags []object The groups`, `paths object The addresses`, `components object What is in several places`, `security []object How to sign in`, `x-mcp-tools []object The tools for assistants, as tools/list of MCP gives them`, `x-only-people []object The addresses no program can use, and why`}},
		{id: "mcp", call: "POST /mcp", title: "MCP, for Claude and other assistants", about: "JSON-RPC 2.0, one question at a time: initialize, ping, tools/list and tools/call. The tools are [on their own page](mcp.md).", body: []string{`jsonrpc! string = "2.0"`, `id integer Your number for the question. Without it nothing is answered (202) = 1`, `method! string What = "tools/call"`, `params object What belongs to it = {"name": "search", "arguments": {"query": "tomatoes"}}`}, answer: []string{`jsonrpc! string = "2.0"`, `id! integer The number of the question = 1`, `result object The answer = {"content": [{"type": "text", "text": "page mine: Documents/House/Garden.md: …"}], "isError": false}`, `error object Or what went wrong with the question itself`}},
	}},
}

// onlyWebsite are the addresses no program can use, and why. The reference names them, so that nobody has to wonder.
var onlyWebsite = []struct{ about, prefixes string }{
	{"Signing in, and what belongs to it: passkeys, devices, the recovery code, keys, phones", "/api/demo /api/setup /api/invited /api/join/ /api/auth/ /api/app/ /api/signout /api/devices /api/ways /api/password /api/over /api/here /api/passkeys/ /api/provider /api/recovery /api/keys"},
	{"What only makes sense for somebody in front of a screen", "/api/activity /api/opened /api/unpack /api/jobs /api/notify"},
	{"Sharing something with certain people, and ending it", "/api/with/"},
	{"Writing on a page together with others while they see it. What a program writes with savePage reaches whoever has the page open all the same", "/api/live /api/s/{token}/live /api/s/{token}/page"},
	{"Things a key shall not be able to do: other servers, people, deleting for good, sealed links", "/api/servers /api/system /api/backup /api/people /api/invites /api/shares/{id}/sealed"},
}

// apiErrors are the words for what went wrong.
var apiErrors = map[string]struct {
	status int
	about  string
}{
	"fixed": {409, "The property has more in it than a word or a list. Change it in the text of the page"}, "owner": {403, "That is for the owner, or for whoever it belongs to"}, "signin": {401, "No key, or one that doesn’t work any more"}, "scope": {403, "The key may not do that, or it is only for one folder"}, "looks": {403, "Whoever shares it lets you look at it, but not change it"}, "gone": {404, "It isn’t there, or not for this key"}, "question": {400, "Something is missing in the question, or a word in it Attic doesn’t know"},
	"exists": {409, "There is something with that name already"}, "changed": {409, "Somebody else has changed the page. params says who (by) and when (time)"}, "offset": {409, "The upload is somewhere else: go on from at in params"}, "busy": {409, "Another piece is just being written"},
	"name": {400, "That name doesn’t work: it has a / in it, or is something no disk takes"}, "inside": {409, "A folder can’t go into itself"}, "folder": {400, "That is a folder"}, "nopage": {400, "That isn’t a page"}, "taskgone": {409, "The item isn’t on the page any more, says something else, or is there more than once"}, "nopicture": {404, "There is no preview of it"}, "size": {400, "That is more than was announced"}, "broken": {400, "It didn’t arrive in one piece"},
	"big": {413, "Too much at once"}, "long": {400, "A text is too long"}, "quota": {507, "Your room is full"}, "full": {507, "The disk is full"}, "wait": {429, "Too many tries. Wait a quarter of an hour"},
	"all": {400, "Choose files or folders, not everything at once"}, "title": {400, "It needs a title"}, "linkname": {400, "Small letters, digits and - only, three at least"}, "namepassword": {400, "A link with a name can be guessed, so it needs a password"}, "linktaken": {409, "There is a link with that name already"},
	"url": {400, "That isn’t an address of a website"}, "shortname": {400, "Letters, digits and - only"}, "shortsealed": {400, "A sealed link can’t be made shorter"}, "shortloop": {400, "That is a short link already"}, "shortmany": {409, "You have very many short links"}, "shortpassword": {400, "A short link with a name leads here, so it needs its password"},
	"link": {404, "The link doesn’t work any more"}, "password": {403, "It needs its password, or wasn’t opened yet"}, "wrong": {403, "That isn’t the password"}, "enough": {507, "That is more than was asked for"},
}

// ---- as OpenAPI

// inOrder is an object whose words stay in the order they were written in.
type inOrder []struct {
	k string
	v any
}

func (o *inOrder) set(k string, v any) {
	*o = append(*o, struct {
		k string
		v any
	}{k, v})
}
func (o inOrder) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.k)
		v, err := json.Marshal(e.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type docField struct {
	name, kind, about string
	always            bool
	like              any
}

func readField(s string) (f docField) {
	s, like, ok := strings.Cut(s, " = ")
	if ok {
		if err := json.Unmarshal([]byte(like), &f.like); err != nil {
			panic(fmt.Sprintf("the reference: %s: %v", like, err))
		}
	}
	f.name, s, _ = strings.Cut(s, " ")
	f.name, f.always = strings.CutSuffix(f.name, "!")
	f.kind, f.about, _ = strings.Cut(s, " ")
	return f
}

func (f docField) schema() map[string]any {
	kind, list := strings.CutPrefix(f.kind, "[]")
	m := map[string]any{}
	switch kind {
	case "string", "boolean", "integer", "object":
		m["type"] = kind
	case "space":
		m["type"], m["pattern"] = "string", "^(mine|shared|with-[0-9]+)$"
	case "time":
		m["type"], m["format"] = "integer", "unix-time"
	case "bytes":
		m["type"], m["format"] = "integer", "int64"
	default:
		m["$ref"] = "#/components/schemas/" + kind
	}
	if list {
		m = map[string]any{"type": "array", "items": m}
	}
	if f.about != "" {
		m["description"] = f.about
	}
	return m
}

// likeOf is an example of something that has these fields.
func likeOf(fields []string) inOrder {
	out := inOrder{}
	for _, s := range fields {
		f := readField(s)
		if f.like == nil {
			if !f.always && !strings.HasPrefix(f.kind, "[]") {
				continue
			}
			kind, list := strings.CutPrefix(f.kind, "[]")
			for _, x := range schemas {
				if x.name == kind {
					f.like = likeOf(x.fields)
				}
			}
			if f.like == nil {
				continue
			}
			if list {
				f.like = []any{f.like}
			}
		}
		out.set(f.name, f.like)
	}
	return out
}

func object(fields []string) map[string]any {
	props, need := inOrder{}, []string{}
	for _, s := range fields {
		f := readField(s)
		props.set(f.name, f.schema())
		if f.always {
			need = append(need, f.name)
		}
	}
	m := map[string]any{"type": "object", "properties": props}
	if len(need) > 0 {
		m["required"] = need
	}
	return m
}

// everyRoute is routes, by a name the routes don't lead back to.
var everyRoute []route

func init() { everyRoute = routes }

func (o op) route() route {
	method, path, _ := strings.Cut(o.call, " ")
	for _, rt := range everyRoute {
		if rt.method == method && rt.path == path {
			return rt
		}
	}
	return route{}
}

// words are all errors an address can say.
func (o op) words() []string {
	words, rt := strings.Fields(o.errors), o.route()
	add := func(more ...string) {
		for _, w := range more {
			if !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	if len(o.in) > 0 || o.body != nil {
		add("question")
	}
	for _, s := range append(append([]string{}, o.in...), o.body...) {
		switch readField(s).name {
		case "path", "items", "names", "dir":
			add("name", "gone")
		case "id", "ids", "item":
			add("gone")
		}
	}
	if rt.key != "" {
		add("signin", "scope")
	}
	return words
}

func (o op) openAPI(tag string) map[string]any {
	rt := o.route()
	m := map[string]any{"operationId": o.id, "tags": []string{tag}, "summary": o.title}
	about := o.about
	may := map[string]string{mayLook: "The key has to be allowed to look.", mayChange: "The key has to be allowed to change things.", mayShare: "The key has to be allowed to make links."}[rt.key]
	if rt.key != "" {
		m["x-may"] = rt.key
		if rt.wide {
			may += " One that is only for one folder can’t use this."
			m["x-whole"] = true
		}
	} else {
		m["security"] = []any{map[string]any{}}
	}
	if about = strings.TrimSpace(about + "\n\n" + may); about != "" {
		m["description"] = about
	}
	params := []any{}
	for _, s := range o.in {
		f := readField(s)
		p := map[string]any{"name": f.name, "in": "query", "description": f.about, "schema": f.schema()}
		if strings.Contains(rt.path, "{"+f.name+"}") {
			p["in"] = "path"
		}
		delete(p["schema"].(map[string]any), "description")
		if f.always {
			p["required"] = true
		}
		if f.like != nil {
			if p["example"] = f.like; strings.HasPrefix(f.kind, "[]") {
				p["example"] = []any{f.like}
			}
		}
		params = append(params, p)
	}
	if o.id == "sendPiece" || o.id == "linkPiece" {
		params = append(params, map[string]any{"name": "X-Piece-Sha256", "in": "header", "description": "The SHA-256 of the piece, hexadecimal", "schema": map[string]any{"type": "string"}})
	}
	if len(params) > 0 {
		m["parameters"] = params
	}
	if o.bytes != "" {
		m["requestBody"] = map[string]any{"required": true, "description": o.bytes, "content": map[string]any{"application/octet-stream": map[string]any{"schema": map[string]any{"type": "string", "format": "binary"}}}}
	} else if o.body != nil {
		m["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": object(o.body), "example": likeOf(o.body)}}}
	}
	res := inOrder{}
	switch {
	case o.file != "":
		res.set("200", map[string]any{"description": "The file", "content": map[string]any{o.file: map[string]any{"schema": map[string]any{"type": "string", "format": "binary"}}}})
	case o.answer != nil:
		res.set("200", map[string]any{"description": "It worked", "content": map[string]any{"application/json": map[string]any{"schema": object(o.answer), "example": likeOf(o.answer)}}})
	default:
		res.set("200", map[string]any{"description": "It worked", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}, "example": map[string]any{}}}})
	}
	words := o.words()
	for _, status := range []int{400, 401, 403, 404, 409, 413, 429, 507} {
		var said []string
		for _, w := range words {
			if e, ok := apiErrors[w]; !ok {
				panic("the reference: no error " + w)
			} else if e.status == status {
				said = append(said, "`"+w+"`: "+e.about)
			}
		}
		if len(said) > 0 {
			res.set(fmt.Sprint(status), map[string]any{"description": strings.Join(said, "\n"), "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}})
		}
	}
	m["responses"] = res
	return m
}

// openAPI is the whole reference.
func openAPI(at string) map[string]any {
	paths, tags, all := inOrder{}, []any{}, map[string]int{}
	for _, g := range opGroups {
		t := map[string]any{"name": g.title}
		if g.about != "" {
			t["description"] = g.about
		}
		tags = append(tags, t)
		for _, o := range g.ops {
			method, path, _ := strings.Cut(o.call, " ")
			i, ok := all[path]
			if !ok {
				i, all[path] = len(paths), len(paths)
				paths.set(path, &inOrder{})
			}
			paths[i].v.(*inOrder).set(strings.ToLower(method), o.openAPI(g.title))
		}
	}
	things := inOrder{}
	for _, s := range schemas {
		m := object(s.fields)
		m["description"] = s.about
		m["examples"] = []any{likeOf(s.fields)}
		things.set(s.name, m)
	}
	words := inOrder{}
	for _, status := range []int{400, 401, 403, 404, 409, 413, 429, 507} {
		for _, k := range slices.Sorted(maps.Keys(apiErrors)) {
			if apiErrors[k].status == status {
				words.set(k, apiErrors[k].about)
			}
		}
	}
	things.set("Error", map[string]any{"type": "object", "description": "What went wrong.", "required": []string{"error"}, "properties": inOrder{{"error", map[string]any{"type": "string", "description": "One word for it", "x-words": words}}, {"params", map[string]any{"type": "object", "description": "More about it, for some"}}}, "examples": []any{map[string]any{"error": "exists"}}})
	assistants := []any{}
	for _, t := range tools {
		s := t.schema()
		s["may"] = t.may
		assistants = append(assistants, s)
	}
	other := []any{}
	for _, o := range onlyWebsite {
		other = append(other, map[string]any{"about": o.about, "addresses": strings.Fields(o.prefixes)})
	}
	return map[string]any{
		"openapi": "3.1.0", "jsonSchemaDialect": "https://json-schema.org/draft/2020-12/schema",
		"info": map[string]any{"title": "Attic", "version": "1", "license": map[string]any{"name": "MIT", "identifier": "MIT"},
			"description": "Files, pages and links of an Attic, for scripts and other programs. Make a key on the website under Account, “Keys for apps”, say there what it may do, and send it along as `Authorization: Bearer attic_…`.\n\nTimes are seconds since 1970, sizes are bytes. When something goes wrong the status is 400 or more, and the answer has one word that says what: `{\"error\": \"exists\"}`. A word in a question that Attic doesn’t know is an error too."},
		"servers": []any{map[string]any{"url": at}}, "tags": tags, "paths": paths, "security": []any{map[string]any{"key": []string{}}},
		"components":    map[string]any{"securitySchemes": map[string]any{"key": map[string]any{"type": "http", "scheme": "bearer", "description": "A key from Account, “Keys for apps”. It begins with attic_"}}, "schemas": things},
		"x-mcp-tools":   assistants,
		"x-only-people": other,
	}
}

var openAPIFile struct {
	mu sync.Mutex
	at string
	b  []byte
}

func (c *call) openAPI() error {
	f, at := &openAPIFile, c.base()
	f.mu.Lock()
	if f.at != at { // it is large, so it is kept; the address in it is nearly always the same
		f.at = at
		f.b, _ = json.Marshal(openAPI(at))
	}
	b := f.b
	f.mu.Unlock()
	c.w.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.done = true
	_, err := c.w.Write(b)
	return err
}
