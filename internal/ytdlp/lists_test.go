package ytdlp_test

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

func TestAMixLinkWithoutAVideoIsRefusedWithoutAskingYTDLP(t *testing.T) {
	for _, link := range []string{
		"https://www.youtube.com/watch?list=RDdQw4w9WgXcQ",
		"https://www.youtube.com/playlist?list=RDMMdQw4w9WgXcQ",
		"https://music.youtube.com/playlist?list=RDAMVMdQw4w9WgXcQ",
	} {
		p, argsFile := fakeYTDLP(t, "echo '"+video+"'")
		if _, err := p.Info(t.Context(), link, ""); !errors.Is(err, ytdlp.ErrMix) {
			t.Errorf("Info(%s) = %v, want ErrMix", link, err)
		}
		if _, err := os.Stat(argsFile); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Info(%s) ran yt-dlp", link)
		}
	}
}

func TestAMixLinkWithAVideoIsThatVideo(t *testing.T) {
	p, argsFile := fakeYTDLP(t, "echo '"+video+"'")
	info, err := p.Info(t.Context(), "https://www.youtube.com/watch?v=abc&list=RDabc&start_radio=1", "")
	if err != nil {
		t.Fatal(err)
	}
	if info.IsPlaylist() || info.Title != "Song" || info.List != "" {
		t.Errorf("info = %+v, want the video, with no playlist to queue", info)
	}
	// yt-dlp isn't even told about the Mix.
	if args := readArgs(t, argsFile); args[len(args)-1] != "https://www.youtube.com/watch?v=abc" {
		t.Errorf("args = %q, want the link without its Mix", args)
	}
}

func TestAMixYTDLPExpandsAnywayIsRefused(t *testing.T) {
	p, _ := fakeYTDLP(t, `echo '{"_type":"playlist","id":"RDabc","title":"Mix","extractor_key":"YoutubeTab","entries":[`+
		`{"url":"https://www.youtube.com/watch?v=a","title":"A"}]}'`)
	if _, err := p.Info(t.Context(), "https://www.youtube.com/@band/mix", ""); !errors.Is(err, ytdlp.ErrMix) {
		t.Errorf("Info = %v, want ErrMix", err)
	}
}

func TestAVideoLinkThatNamesAListSaysHowToQueueTheList(t *testing.T) {
	for link, want := range map[string]string{
		"https://www.youtube.com/watch?v=abc&list=PLx1&index=3": "https://www.youtube.com/playlist?list=PLx1",
		"https://youtu.be/abc?list=PLx1":                        "https://www.youtube.com/playlist?list=PLx1",
		"https://music.youtube.com/watch?v=abc&list=OLAK5uy_x":  "https://music.youtube.com/playlist?list=OLAK5uy_x",
		"https://www.youtube.com/watch?v=abc":                   "",
	} {
		p, _ := fakeYTDLP(t, "echo '"+video+"'")
		info, err := p.Info(t.Context(), link, "")
		if err != nil {
			t.Fatal(err)
		}
		if info.IsPlaylist() || info.List != want {
			t.Errorf("Info(%s).List = %q, want %q", link, info.List, want)
		}
	}
}

func TestAPlaylistLinkNamesNoListBesidesItself(t *testing.T) {
	p, _ := fakeYTDLP(t, `echo '{"_type":"playlist","id":"PLx1","title":"Hits","entries":[]}'`)
	info, err := p.Info(t.Context(), "https://www.youtube.com/playlist?list=PLx1", "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsPlaylist() || info.List != "" {
		t.Errorf("info = %+v, want the playlist itself", info)
	}
}
