package main

import "testing"

func TestMediaDetailsMatchFileKind(t *testing.T) {
	for _, tc := range []struct {
		ext, json string
		want      mediaDetails
	}{
		{".mp4", `{"streams":[{"width":640,"height":360,"r_frame_rate":"25/1","duration":"60.000000"}]}`, mediaDetails{Width: 640, Height: 360, FPS: 25, Duration: 60}},
		{".lrf", `{"streams":[{"width":1280,"height":720,"r_frame_rate":"0/0","duration":"N/A"}],"format":{"duration":"4.68"}}`, mediaDetails{Width: 1280, Height: 720, Duration: 4.68}},
		{".jpg", `{"streams":[{"width":8000,"height":4512,"r_frame_rate":"25/1"}],"format":{"duration":"0.04"}}`, mediaDetails{Width: 8000, Height: 4512}},
		{".wav", `{"streams":[{"sample_rate":"48000","channels":2,"duration":"4.672","r_frame_rate":"0/0"}]}`, mediaDetails{SampleRate: 48000, Channels: 2, Duration: 4.672}},
		{".mov", `{"streams":[{"width":10,"height":10,"r_frame_rate":"30000/1001","duration":"NaN"}],"format":{"duration":"Inf"}}`, mediaDetails{Width: 10, Height: 10, FPS: 30000.0 / 1001}},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			if got := parseDetails(tc.ext, []byte(tc.json)); got == nil || *got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	for _, raw := range []string{"", `{"streams":[]}`, `{"streams":[{}]}`, `{"streams":[{"width":"unknown"}]}`} {
		if parseDetails(".mp4", []byte(raw)) != nil || parseDetails(".wav", []byte(raw)) != nil {
			t.Fatal("accepted incomplete metadata")
		}
	}
}
