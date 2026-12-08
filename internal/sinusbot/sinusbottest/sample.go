package sinusbottest

// Ids of the Sample's entries, for tests that look them up.
const (
	FolderRock     = "ca7f9bee-bd91-47f5-ba4d-29a26f1bad2e"
	FolderClassics = "6fe705ff-c59a-40cc-9efa-35f1fee39165"
	FolderUnicode  = "809b53fb-d550-412b-ae83-f31677e1906a"
	FolderEmpty    = "7d84e98f-0602-479b-97ec-0f1329dc2469"

	TrackTaggedMP3   = "244b1ccd-53c0-4a03-a05c-a227a0e53e9e"
	TrackVorbis      = "b1cd9de5-622e-4bec-a3a8-f41195bc6526"
	TrackOpus        = "2236e18d-6fd6-42ff-9f96-a37d40bbe1e8"
	TrackAAC         = "262ad5be-bf81-48e7-a296-ec98d934687e"
	TrackFLAC        = "8f65d325-1515-481f-80c5-9106568cc193"
	TrackUntagged    = "5c1e0a43-7d55-4b8e-9c2f-1a3b4c5d6e70"
	TrackUnicodeName = "6d2f1b54-8e66-4c9f-8d30-2b4c5d6e7f81"
	TrackDuplicate   = "7e302c65-9f77-4da0-9e41-3c5d6e7f8092"
	TrackEdited      = "8f413d76-a088-4eb1-8f52-4d6e7f8091a3"
	TrackUnicodeTags = "90524e87-b199-4fc2-a063-5e7f8091a2b4"

	URLRadio   = "78366f5e-6512-48d3-869b-e716961021fb"
	URLYouTube = "242d3b19-fa13-4264-ad62-436fc6e63f68"

	PlaylistA       = "e795a3bf-e9c4-4d37-b817-3245cb2559e2"
	PlaylistUmlauts = "cd4bc3e7-902c-4ac7-b12c-d0d234231d86"
	PlaylistEmpty   = "4298ddf3-df8e-43ba-8ad2-7563c107417b"
)

// Sample is a Library shaped like the sandbox SinusBot's (see
// docs/sinusbot-library-format.md): nested and unicode folders, an empty
// folder, Tracks with and without metadata, two Tracks on one blob, a
// radio and a YouTube URL entry, and Playlists with a URL entry, a
// repeated Track and no entries.
//
// The clips are generated WAV tones, so the blobs carry no tags: Tracks
// whose metadata SinusBot didn't read (Vorbis, Opus, unicode file name)
// have none here either.
func Sample() Fixture {
	return Fixture{
		Folders: []Folder{
			{UUID: FolderRock, Title: "Rock"},
			{UUID: FolderClassics, Parent: FolderRock, Title: "Classics"},
			{UUID: FolderUnicode, Title: "Ünïcödé Földer ♫"},
			{UUID: FolderEmpty, Title: "Empty Folder"},
		},
		Tracks: []Track{
			{UUID: TrackTaggedMP3, Title: "Tagged MP3", Artist: "Test Artist A", Album: "Album One", Audio: Clip(1), DurationMS: 500},
			{UUID: TrackVorbis, Parent: FolderRock, Audio: Clip(2), DurationMS: 500},
			{UUID: TrackOpus, Parent: FolderClassics, Audio: Clip(3), DurationMS: 500},
			{UUID: TrackAAC, Parent: FolderClassics, Title: "Tagged AAC", Artist: "Test Artist B", Album: "Album Two", Audio: Clip(4), DurationMS: 500},
			{UUID: TrackFLAC, Title: "Tagged FLAC", Artist: "Test Artist C", Album: "Album Three", Audio: Clip(5), DurationMS: 500},
			{UUID: TrackUntagged, Title: "Untagged WAV (titled in SinusBot)", Audio: Clip(6), DurationMS: 500},
			{UUID: TrackUnicodeName, Parent: FolderUnicode, Audio: Clip(7), DurationMS: 500},
			{UUID: TrackDuplicate, Title: "Tagged MP3", Artist: "Test Artist A", Album: "Album One", Audio: Clip(1), DurationMS: 500},
			{UUID: TrackEdited, Title: "Renamed in SinusBot", Artist: "Edited Artist", Album: "Edited Album", Audio: Clip(9), DurationMS: 500, Playcount: 3},
			{UUID: TrackUnicodeTags, Title: `Ümlaut "Quoted" Tïtle`, Artist: "Àrtist ✓", Album: "Ålbum", Audio: Clip(10), DurationMS: 500},
		},
		URLs: []URL{
			{UUID: URLRadio, Title: "Test Radio Stream", URL: "http://radio.example.invalid/stream.mp3"},
			{UUID: URLYouTube, Parent: FolderRock, Title: "YouTube URL entry", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		},
		Playlists: []Playlist{
			{UUID: PlaylistA, Name: "Test Playlist A", Entries: []string{TrackTaggedMP3, TrackAAC, TrackEdited, URLRadio}},
			{UUID: PlaylistUmlauts, Name: "Plälist mit Ümlauten ♫", Entries: []string{TrackFLAC, TrackTaggedMP3, TrackTaggedMP3}},
			{UUID: PlaylistEmpty, Name: "Empty Playlist"},
		},
	}
}
