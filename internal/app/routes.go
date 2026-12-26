package app

// routes is every address the server knows. Nothing works that isn't in here.
var routes = []route{
	{method: "GET", path: "/api/health", who: anyone, share: true, wall: true, do: func(c *call) error { return c.a.db.Ping() }},
	{method: "GET", path: "/api/status", who: anyone, do: (*call).status},
	{method: "GET", path: "/api/openapi.json", who: anyone, do: (*call).openAPI},

	{method: "GET", path: "/api/here", who: anyone, wall: true, do: (*call).hereIs},

	// coming in
	{method: "POST", path: "/api/demo", who: anyone, do: (*call).demoStart},
	{method: "POST", path: "/api/setup", who: anyone, real: true, do: (*call).setupCode},
	{method: "POST", path: "/api/invited", who: anyone, real: true, do: (*call).inviteLook},
	{method: "POST", path: "/api/join/start", who: anyone, real: true, do: (*call).joinStart},
	{method: "POST", path: "/api/join/finish", who: anyone, real: true, do: (*call).joinFinish},
	{method: "POST", path: "/api/join/password", who: anyone, real: true, do: (*call).joinPassword},
	{method: "POST", path: "/api/auth/password", who: anyone, real: true, do: (*call).passwordIn},
	{method: "POST", path: "/api/auth/come", who: anyone, real: true, do: (*call).come},
	{method: "POST", path: "/api/auth/passkey/start", who: anyone, real: true, do: (*call).keyStart},
	{method: "POST", path: "/api/auth/passkey/finish", who: anyone, real: true, do: (*call).keyFinish},
	{method: "POST", path: "/api/auth/provider", who: anyone, real: true, do: (*call).providerStart},
	{method: "GET", path: "/api/auth/provider/back", who: anyone, real: true, do: (*call).providerBack},
	{method: "POST", path: "/api/auth/recovery", who: anyone, real: true, do: (*call).recover},

	// the app on a phone
	{method: "POST", path: "/api/app/allow", who: person, fresh: true, do: (*call).appAllow},
	{method: "POST", path: "/api/app/pair", who: person, fresh: true, do: (*call).appPair},
	{method: "POST", path: "/api/app/key", who: anyone, do: (*call).appKey},
	{method: "POST", path: "/api/app/presence", who: person, fresh: true, do: (*call).appPresence},
	{method: "POST", path: "/api/app/prove", who: person, do: (*call).appProve},
	{method: "GET", path: "/api/app/page", who: person, do: (*call).appPage},

	// somebody's own account
	{method: "GET", path: "/api/me", who: person, key: mayLook, wide: true, do: (*call).me},
	{method: "PUT", path: "/api/me", who: person, do: (*call).rename},
	{method: "POST", path: "/api/signout", who: person, do: (*call).signOut},
	{method: "GET", path: "/api/devices", who: person, do: (*call).devices},
	{method: "DELETE", path: "/api/devices", who: person, do: (*call).devicesOut},
	{method: "DELETE", path: "/api/devices/{id}", who: person, do: (*call).deviceOut},
	{method: "GET", path: "/api/ways", who: person, do: (*call).ways},
	{method: "POST", path: "/api/passkeys/start", who: person, real: true, fresh: true, do: (*call).keyAddStart},
	{method: "POST", path: "/api/passkeys/finish", who: person, real: true, fresh: true, do: (*call).keyAddFinish},
	{method: "DELETE", path: "/api/passkeys/{id}", who: person, real: true, fresh: true, do: (*call).keyDrop},
	{method: "DELETE", path: "/api/provider", who: person, real: true, fresh: true, do: (*call).unlink},
	{method: "PUT", path: "/api/password", who: person, real: true, fresh: true, do: (*call).passwordSet},
	{method: "DELETE", path: "/api/password", who: person, real: true, fresh: true, do: (*call).passwordDrop},
	{method: "POST", path: "/api/over", who: person, real: true, fresh: true, do: (*call).comeOver},
	{method: "POST", path: "/api/recovery", who: person, real: true, fresh: true, do: (*call).recoveryNew},
	{method: "GET", path: "/api/activity", who: person, do: (*call).activity},

	// what certain people share with each other
	{method: "GET", path: "/api/with", who: person, real: true, key: mayLook, wide: true, do: (*call).with},
	{method: "PUT", path: "/api/with", who: person, real: true, do: (*call).withSet},
	{method: "DELETE", path: "/api/with/{id}", who: person, real: true, do: (*call).withEnd},

	// files
	{method: "GET", path: "/api/files", who: person, key: mayLook, do: (*call).list},
	{method: "POST", path: "/api/folders", who: person, key: mayChange, do: (*call).folderNew},
	{method: "POST", path: "/api/move", who: person, key: mayChange, body: 1 << 20, do: (*call).move},
	{method: "POST", path: "/api/copy", who: person, key: mayChange, body: 1 << 20, do: (*call).copy},
	{method: "GET", path: "/api/raw", who: person, key: mayLook, do: (*call).raw},
	{method: "PUT", path: "/api/raw", who: person, key: mayChange, body: whole, do: (*call).put},
	{method: "GET", path: "/api/thumb", who: person, key: mayLook, do: (*call).thumb},
	{method: "GET", path: "/api/zip", who: person, key: mayLook, do: (*call).zip},
	{method: "GET", path: "/api/search", who: person, key: mayLook, wide: true, do: (*call).search},
	{method: "GET", path: "/api/text", who: person, key: mayLook, do: (*call).text},
	{method: "GET", path: "/api/recent", who: person, key: mayLook, wide: true, do: (*call).recent},
	{method: "GET", path: "/api/opened", who: person, do: (*call).openedList},
	{method: "POST", path: "/api/opened", who: person, do: (*call).openedNote},
	{method: "GET", path: "/api/favorites", who: person, key: mayLook, wide: true, do: (*call).favorites},
	{method: "POST", path: "/api/favorites", who: person, do: (*call).star},
	{method: "POST", path: "/api/uploads", who: person, key: mayChange, do: (*call).uploadNew},
	{method: "GET", path: "/api/uploads/{id}", who: person, key: mayChange, do: (*call).uploadAt},
	{method: "PUT", path: "/api/uploads/{id}", who: person, key: mayChange, body: Piece, do: (*call).uploadPiece},
	{method: "POST", path: "/api/uploads/{id}/done", who: person, key: mayChange, do: (*call).uploadDone},
	{method: "DELETE", path: "/api/uploads/{id}", who: person, key: mayChange, do: (*call).uploadDrop},
	{method: "GET", path: "/api/versions", who: person, key: mayLook, do: (*call).versions},
	{method: "GET", path: "/api/versions/{id}", who: person, key: mayLook, wide: true, do: (*call).versionRaw},
	{method: "POST", path: "/api/versions/{id}/restore", who: person, key: mayChange, wide: true, do: (*call).versionBack},
	{method: "GET", path: "/api/trash", who: person, key: mayLook, wide: true, do: (*call).trashList},
	{method: "POST", path: "/api/trash", who: person, key: mayChange, body: 1 << 20, do: (*call).trash},
	{method: "POST", path: "/api/trash/restore", who: person, key: mayChange, wide: true, do: (*call).trashBack},
	{method: "DELETE", path: "/api/trash", who: person, fresh: true, do: (*call).trashEmpty},

	// pages
	{method: "GET", path: "/api/pages", who: person, key: mayLook, wide: true, do: (*call).pages},
	{method: "GET", path: "/api/pages/broken", who: person, key: mayLook, wide: true, do: (*call).pagesBroken},
	{method: "POST", path: "/api/pages", who: person, key: mayChange, body: 4 << 20, do: (*call).pageNew},
	{method: "POST", path: "/api/pages/move", who: person, key: mayChange, wide: true, do: (*call).pageMove},
	{method: "POST", path: "/api/pages/trash", who: person, key: mayChange, wide: true, do: (*call).pageTrash},
	{method: "PUT", path: "/api/pages/order", who: person, key: mayChange, wide: true, body: 1 << 20, do: (*call).pageOrder},
	{method: "GET", path: "/api/page", who: person, key: mayLook, do: (*call).page},
	{method: "PUT", path: "/api/page", who: person, key: mayChange, body: 4 << 20, do: (*call).pageSave},
	{method: "PUT", path: "/api/page/props", who: person, key: mayChange, body: 1 << 20, do: (*call).pageProps},
	{method: "GET", path: "/api/tags", who: person, key: mayLook, wide: true, do: (*call).tags},
	{method: "PUT", path: "/api/tags", who: person, key: mayChange, wide: true, do: (*call).tagChange},
	{method: "GET", path: "/api/tasks", who: person, key: mayLook, wide: true, do: (*call).tasks},
	{method: "POST", path: "/api/tasks", who: person, key: mayChange, do: (*call).taskNew},
	{method: "PUT", path: "/api/tasks", who: person, key: mayChange, do: (*call).taskTick},
	{method: "GET", path: "/api/inside", who: person, key: mayLook, wide: true, do: (*call).inside},

	// several people on one, at the same moment
	{method: "POST", path: "/api/live", who: person, do: (*call).liveJoin},
	{method: "GET", path: "/api/live/{id}", who: person, do: (*call).liveEvents},
	{method: "POST", path: "/api/live/{id}", who: person, body: 4 << 20, do: (*call).liveDo},
	{method: "PUT", path: "/api/live/{id}", who: person, body: 12 << 20, do: (*call).liveSave},

	// what is said about them
	{method: "GET", path: "/api/comments", who: person, key: mayLook, do: (*call).talk},
	{method: "GET", path: "/api/comments/open", who: person, key: mayLook, wide: true, do: (*call).talkOpen},
	{method: "POST", path: "/api/comments", who: person, key: mayChange, do: (*call).talkNew},
	{method: "PUT", path: "/api/comments/places", who: person, key: mayChange, body: 8 << 20, do: (*call).talkPlaces},
	{method: "PUT", path: "/api/comments/{id}", who: person, key: mayChange, do: (*call).talkChange},
	{method: "DELETE", path: "/api/comments/{id}", who: person, key: mayChange, do: (*call).talkDrop},

	// what takes longer
	{method: "POST", path: "/api/unpack", who: person, do: (*call).unpack},
	{method: "GET", path: "/api/jobs", who: person, do: (*call).jobList},
	{method: "DELETE", path: "/api/jobs/{id}", who: person, do: (*call).jobStop},

	// other servers, to grab a file from
	{method: "GET", path: "/api/servers", who: owner, do: (*call).serverList},
	{method: "POST", path: "/api/servers", who: owner, fresh: true, do: (*call).serverNew},
	{method: "PUT", path: "/api/servers/{id}", who: owner, fresh: true, do: far((*call).serverChange)},
	{method: "DELETE", path: "/api/servers/{id}", who: owner, fresh: true, do: far((*call).serverDrop)},
	{method: "POST", path: "/api/servers/{id}/key", who: owner, fresh: true, do: far((*call).serverKey)},
	{method: "POST", path: "/api/servers/{id}/open", who: owner, fresh: true, do: far((*call).serverOpen)},
	{method: "POST", path: "/api/servers/{id}/close", who: owner, do: far((*call).serverClose)},
	{method: "GET", path: "/api/servers/{id}/files", who: owner, do: inside((*call).serverFiles)},
	{method: "GET", path: "/api/servers/{id}/raw", who: owner, do: inside((*call).serverRaw)},
	{method: "GET", path: "/api/servers/{id}/zip", who: owner, do: inside((*call).serverZip)},
	{method: "POST", path: "/api/servers/{id}/copy", who: owner, body: 1 << 20, do: inside((*call).serverCopy)},

	// keys for apps and scripts
	{method: "GET", path: "/api/keys", who: person, do: (*call).keyList},
	{method: "POST", path: "/api/keys", who: person, fresh: true, do: (*call).keyNew},
	{method: "DELETE", path: "/api/keys/{id}", who: person, do: (*call).keyEnd},

	// share links, for whoever makes them
	{method: "GET", path: "/api/shares", who: person, key: mayShare, wide: true, do: (*call).shareList},
	{method: "POST", path: "/api/shares", who: person, key: mayShare, body: 1 << 20, do: (*call).shareNew},
	{method: "PUT", path: "/api/shares/{id}", who: person, key: mayShare, wide: true, do: (*call).shareChange},
	{method: "DELETE", path: "/api/shares/{id}", who: person, key: mayShare, wide: true, do: (*call).shareDrop},
	{method: "GET", path: "/api/shares/{id}/qr", who: person, key: mayShare, wide: true, do: (*call).shareQR},
	{method: "POST", path: "/api/shares/{id}/sealed", who: person, do: (*call).sealNew},

	// short links. Where they lead to is no address in here: page looks for them
	{method: "GET", path: "/api/shorts", who: person, real: true, key: mayShare, wide: true, do: (*call).shortList},
	{method: "POST", path: "/api/shorts", who: person, real: true, key: mayShare, wide: true, do: (*call).shortNew},
	{method: "PUT", path: "/api/shorts/{id}", who: person, real: true, key: mayShare, wide: true, do: (*call).shortChange},
	{method: "DELETE", path: "/api/shorts/{id}", who: person, real: true, key: mayShare, wide: true, do: (*call).shortDrop},
	{method: "GET", path: "/api/shorts/{id}/qr", who: person, real: true, key: mayShare, wide: true, do: (*call).shortQR},
	{method: "PUT", path: "/api/notify", who: person, real: true, do: (*call).notifyChange},

	// and for whoever has one. These are the only ones the address for share links knows
	{method: "POST", path: "/api/s/{token}", who: anyone, share: true, do: (*call).shareOpen},
	{method: "GET", path: "/api/s/{token}/files", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedList)},
	{method: "GET", path: "/api/s/{token}/raw", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedRaw)},
	{method: "GET", path: "/api/s/{token}/thumb", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedThumb)},
	{method: "GET", path: "/api/s/{token}/zip", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedZip)},
	{method: "GET", path: "/api/s/{token}/comments", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedTalk)},
	{method: "POST", path: "/api/s/{token}/comments", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedSay)},
	{method: "DELETE", path: "/api/s/{token}/comments/{id}", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedUnsay)},
	{method: "GET", path: "/api/s/{token}/page", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedText)},
	{method: "POST", path: "/api/s/{token}/live", who: anyone, share: true, do: visiting(shareFiles, (*call).liveJoin)},
	{method: "GET", path: "/api/s/{token}/live/{id}", who: anyone, share: true, do: visiting(shareFiles, (*call).liveEvents)},
	{method: "POST", path: "/api/s/{token}/live/{id}", who: anyone, share: true, body: 2 << 20, do: visiting(shareFiles, (*call).liveDo)},
	{method: "PUT", path: "/api/s/{token}/live/{id}", who: anyone, share: true, body: 8 << 20, do: visiting(shareFiles, (*call).liveSave)},
	{method: "GET", path: "/api/s/{token}/sealed", who: anyone, share: true, do: visiting(shareSealed, (*call).sealedRaw)},
	{method: "POST", path: "/api/s/{token}/uploads", who: anyone, share: true, do: visiting(shareRequest, (*call).sharedUpload)},
	{method: "GET", path: "/api/s/{token}/uploads/{id}", who: anyone, share: true, do: visiting(shareRequest, (*call).uploadAt)},
	{method: "PUT", path: "/api/s/{token}/uploads/{id}", who: anyone, share: true, body: Piece, do: visiting(shareRequest, (*call).uploadPiece)},
	{method: "POST", path: "/api/s/{token}/uploads/{id}/done", who: anyone, share: true, do: visiting(shareRequest, (*call).uploadDone)},
	{method: "DELETE", path: "/api/s/{token}/uploads/{id}", who: anyone, share: true, do: visiting(shareRequest, (*call).uploadDrop)},

	// for the owner
	{method: "GET", path: "/api/system", who: owner, do: (*call).system},
	{method: "PUT", path: "/api/system/address", who: owner, real: true, fresh: true, do: (*call).addressSet},
	{method: "PUT", path: "/api/system/reading", who: owner, real: true, do: (*call).readingSet},
	{method: "GET", path: "/api/backup", who: owner, real: true, do: (*call).backup},
	{method: "PUT", path: "/api/backup", who: owner, real: true, fresh: true, do: (*call).backupSet},
	{method: "DELETE", path: "/api/backup", who: owner, real: true, fresh: true, do: (*call).backupOff},
	{method: "POST", path: "/api/backup/sign", who: owner, real: true, fresh: true, do: (*call).backupSign},
	{method: "POST", path: "/api/backup/sign/{id}", who: owner, real: true, do: (*call).backupSigned},
	{method: "POST", path: "/api/backup/now", who: owner, real: true, do: (*call).backupNow},
	{method: "POST", path: "/api/backup/key", who: owner, real: true, fresh: true, do: (*call).backupKey},
	{method: "GET", path: "/api/backup/days", who: owner, real: true, do: (*call).backupDays},
	{method: "GET", path: "/api/backup/days/{id}", who: owner, real: true, do: (*call).backupFiles},
	{method: "POST", path: "/api/backup/days/{id}/back", who: owner, real: true, fresh: true, body: 1 << 20, do: (*call).backupBack},
	{method: "GET", path: "/api/people", who: owner, do: (*call).people},
	{method: "PUT", path: "/api/people/{id}", who: owner, fresh: true, do: (*call).personChange},
	{method: "DELETE", path: "/api/people/{id}", who: owner, fresh: true, do: (*call).personDrop},
	{method: "POST", path: "/api/invites", who: owner, fresh: true, do: (*call).invite},
	{method: "DELETE", path: "/api/invites/{id}", who: owner, do: (*call).inviteDrop},

	// for Claude and other assistants
	{method: "POST", path: "/mcp", who: person, key: mayLook, body: 8 << 20, do: (*call).mcp},

	// for programs that open Attic like a disk
	{method: "GET", path: davAt + "/{path...}", who: person, dav: true, key: mayLook, do: (*call).dav},
	{method: "OPTIONS", path: davAt + "/{path...}", who: person, dav: true, key: mayLook, do: (*call).dav},
	{method: "PROPFIND", path: davAt + "/{path...}", who: person, dav: true, key: mayLook, body: 1 << 20, do: (*call).dav},
	{method: "PUT", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, body: whole, do: (*call).dav},
	{method: "DELETE", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, do: (*call).dav},
	{method: "MKCOL", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, do: (*call).dav},
	{method: "MOVE", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, do: (*call).dav},
	{method: "COPY", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, do: (*call).dav},
	{method: "LOCK", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, do: (*call).dav},
	{method: "UNLOCK", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, do: (*call).dav},
	{method: "PROPPATCH", path: davAt + "/{path...}", who: person, dav: true, key: mayChange, body: 1 << 20, do: (*call).dav},
}

// whole is for files that come in one piece: as large as the disk has room for.
const whole = 1 << 50
