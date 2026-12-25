package app

// routes is every address the server knows. Nothing works that isn't in here.
var routes = []route{
	{method: "GET", path: "/api/health", who: anyone, share: true, do: func(c *call) error { return c.a.db.Ping() }},
	{method: "GET", path: "/api/status", who: anyone, do: (*call).status},

	// coming in
	{method: "POST", path: "/api/setup", who: anyone, do: (*call).setupCode},
	{method: "POST", path: "/api/invited", who: anyone, do: (*call).inviteLook},
	{method: "POST", path: "/api/join/start", who: anyone, do: (*call).joinStart},
	{method: "POST", path: "/api/join/finish", who: anyone, do: (*call).joinFinish},
	{method: "POST", path: "/api/auth/passkey/start", who: anyone, do: (*call).keyStart},
	{method: "POST", path: "/api/auth/passkey/finish", who: anyone, do: (*call).keyFinish},
	{method: "POST", path: "/api/auth/provider", who: anyone, do: (*call).providerStart},
	{method: "GET", path: "/api/auth/provider/back", who: anyone, do: (*call).providerBack},
	{method: "POST", path: "/api/auth/recovery", who: anyone, do: (*call).recover},

	// somebody's own account
	{method: "GET", path: "/api/me", who: person, do: (*call).me},
	{method: "PUT", path: "/api/me", who: person, do: (*call).rename},
	{method: "POST", path: "/api/signout", who: person, do: (*call).signOut},
	{method: "GET", path: "/api/devices", who: person, do: (*call).devices},
	{method: "DELETE", path: "/api/devices", who: person, do: (*call).devicesOut},
	{method: "DELETE", path: "/api/devices/{id}", who: person, do: (*call).deviceOut},
	{method: "GET", path: "/api/ways", who: person, do: (*call).ways},
	{method: "POST", path: "/api/passkeys/start", who: person, fresh: true, do: (*call).keyAddStart},
	{method: "POST", path: "/api/passkeys/finish", who: person, fresh: true, do: (*call).keyAddFinish},
	{method: "DELETE", path: "/api/passkeys/{id}", who: person, fresh: true, do: (*call).keyDrop},
	{method: "DELETE", path: "/api/provider", who: person, fresh: true, do: (*call).unlink},
	{method: "POST", path: "/api/recovery", who: person, fresh: true, do: (*call).recoveryNew},
	{method: "GET", path: "/api/activity", who: person, do: (*call).activity},

	// files
	{method: "GET", path: "/api/files", who: person, do: (*call).list},
	{method: "POST", path: "/api/folders", who: person, do: (*call).folderNew},
	{method: "POST", path: "/api/move", who: person, body: 1 << 20, do: (*call).move},
	{method: "POST", path: "/api/copy", who: person, body: 1 << 20, do: (*call).copy},
	{method: "GET", path: "/api/raw", who: person, do: (*call).raw},
	{method: "GET", path: "/api/thumb", who: person, do: (*call).thumb},
	{method: "GET", path: "/api/zip", who: person, do: (*call).zip},
	{method: "GET", path: "/api/search", who: person, do: (*call).search},
	{method: "GET", path: "/api/recent", who: person, do: (*call).recent},
	{method: "GET", path: "/api/opened", who: person, do: (*call).openedList},
	{method: "POST", path: "/api/opened", who: person, do: (*call).openedNote},
	{method: "GET", path: "/api/favorites", who: person, do: (*call).favorites},
	{method: "POST", path: "/api/favorites", who: person, do: (*call).star},
	{method: "POST", path: "/api/uploads", who: person, do: (*call).uploadNew},
	{method: "GET", path: "/api/uploads/{id}", who: person, do: (*call).uploadAt},
	{method: "PUT", path: "/api/uploads/{id}", who: person, body: Piece, do: (*call).uploadPiece},
	{method: "POST", path: "/api/uploads/{id}/done", who: person, do: (*call).uploadDone},
	{method: "DELETE", path: "/api/uploads/{id}", who: person, do: (*call).uploadDrop},
	{method: "GET", path: "/api/versions", who: person, do: (*call).versions},
	{method: "GET", path: "/api/versions/{id}", who: person, do: (*call).versionRaw},
	{method: "POST", path: "/api/versions/{id}/restore", who: person, do: (*call).versionBack},
	{method: "GET", path: "/api/trash", who: person, do: (*call).trashList},
	{method: "POST", path: "/api/trash", who: person, body: 1 << 20, do: (*call).trash},
	{method: "POST", path: "/api/trash/restore", who: person, do: (*call).trashBack},
	{method: "DELETE", path: "/api/trash", who: person, fresh: true, do: (*call).trashEmpty},

	// pages
	{method: "GET", path: "/api/pages", who: person, do: (*call).pages},
	{method: "POST", path: "/api/pages", who: person, body: 4 << 20, do: (*call).pageNew},
	{method: "POST", path: "/api/pages/move", who: person, do: (*call).pageMove},
	{method: "POST", path: "/api/pages/trash", who: person, do: (*call).pageTrash},
	{method: "PUT", path: "/api/pages/order", who: person, body: 1 << 20, do: (*call).pageOrder},
	{method: "GET", path: "/api/page", who: person, do: (*call).page},
	{method: "PUT", path: "/api/page", who: person, body: 4 << 20, do: (*call).pageSave},
	{method: "GET", path: "/api/inside", who: person, do: (*call).inside},

	// what takes longer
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

	// share links, for whoever makes them
	{method: "GET", path: "/api/shares", who: person, do: (*call).shareList},
	{method: "POST", path: "/api/shares", who: person, body: 1 << 20, do: (*call).shareNew},
	{method: "PUT", path: "/api/shares/{id}", who: person, do: (*call).shareChange},
	{method: "DELETE", path: "/api/shares/{id}", who: person, do: (*call).shareDrop},
	{method: "GET", path: "/api/shares/{id}/qr", who: person, do: (*call).shareQR},
	{method: "POST", path: "/api/shares/{id}/sealed", who: person, do: (*call).sealNew},
	{method: "PUT", path: "/api/notify", who: person, do: (*call).notifyChange},

	// and for whoever has one. These are the only ones the address for share links knows
	{method: "POST", path: "/api/s/{token}", who: anyone, share: true, do: (*call).shareOpen},
	{method: "GET", path: "/api/s/{token}/files", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedList)},
	{method: "GET", path: "/api/s/{token}/raw", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedRaw)},
	{method: "GET", path: "/api/s/{token}/thumb", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedThumb)},
	{method: "GET", path: "/api/s/{token}/zip", who: anyone, share: true, do: visiting(shareFiles, (*call).sharedZip)},
	{method: "GET", path: "/api/s/{token}/sealed", who: anyone, share: true, do: visiting(shareSealed, (*call).sealedRaw)},
	{method: "POST", path: "/api/s/{token}/uploads", who: anyone, share: true, do: visiting(shareRequest, (*call).sharedUpload)},
	{method: "GET", path: "/api/s/{token}/uploads/{id}", who: anyone, share: true, do: visiting(shareRequest, (*call).uploadAt)},
	{method: "PUT", path: "/api/s/{token}/uploads/{id}", who: anyone, share: true, body: Piece, do: visiting(shareRequest, (*call).uploadPiece)},
	{method: "POST", path: "/api/s/{token}/uploads/{id}/done", who: anyone, share: true, do: visiting(shareRequest, (*call).uploadDone)},
	{method: "DELETE", path: "/api/s/{token}/uploads/{id}", who: anyone, share: true, do: visiting(shareRequest, (*call).uploadDrop)},

	// for the owner
	{method: "GET", path: "/api/people", who: owner, do: (*call).people},
	{method: "PUT", path: "/api/people/{id}", who: owner, fresh: true, do: (*call).personChange},
	{method: "DELETE", path: "/api/people/{id}", who: owner, fresh: true, do: (*call).personDrop},
	{method: "POST", path: "/api/invites", who: owner, fresh: true, do: (*call).invite},
	{method: "DELETE", path: "/api/invites/{id}", who: owner, do: (*call).inviteDrop},
}
