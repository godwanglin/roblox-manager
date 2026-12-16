package warden

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

var avatarClient = &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func fetchPortrait(ctx context.Context, u *discordgo.User) image.Image {
	if u == nil {
		return nil
	}
	url := strings.Replace(u.AvatarURL("512"), ".gif?", ".png?", 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Host != "cdn.discordapp.com" || req.URL.User != nil {
		return nil
	}
	resp, err := avatarClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width > 512 || cfg.Height > 512 {
		return nil
	}
	img, _ := png.Decode(bytes.NewReader(raw))
	return img
}

// One render holds about 13 MiB. Serialize renders so simultaneous joins do not stack them.
var renderMu sync.Mutex

// Keep the crescent and lower clouds visible on the 2172x724 artwork.
// Sample each edge pixel four times per axis to keep the circular crop smooth.
func (g Greeting) withPortrait(src image.Image) Greeting {
	if src == nil {
		return g
	}
	renderMu.Lock()
	defer renderMu.Unlock()
	out := g.portrait(src)
	if out == nil {
		return g
	}
	if data := encodeBanner(out); data != nil {
		g.Banner = data
	}
	return g
}

// portrait draws the avatar into the decoded artwork in place. The artwork
// decodes to about 6 MiB, so avoid a second full-size copy.
func (g Greeting) portrait(src image.Image) *image.RGBA {
	out := decodeRGBA(g.Banner)
	if out == nil {
		return nil
	}
	// RGBA64At returns the same values as At().RGBA() without boxing a color per sample.
	fast, _ := src.(image.RGBA64Image)
	b := src.Bounds()
	size := float64(min(b.Dx(), b.Dy()))
	const radius = 163
	for y := -radius; y < radius; y++ {
		for x := -radius; x < radius; x++ {
			if x*x+y*y > (radius+2)*(radius+2) {
				continue
			}
			px, py := 1071+x, 201+y
			i := out.PixOffset(px, py)
			bgr, bgg, bgb := uint32(out.Pix[i])*0x101, uint32(out.Pix[i+1])*0x101, uint32(out.Pix[i+2])*0x101
			var red, green, blue uint32
			for sample := 0; sample < 16; sample++ {
				dx := float64(x) + (float64(sample%4)+.5)/4
				dy := float64(y) + (float64(sample/4)+.5)/4
				var r, g, b2, a uint32
				if dx*dx+dy*dy < radius*radius {
					sx := int(math.Floor(float64(b.Dx())/2+dx*size/(2*radius))) + b.Min.X
					sy := int(math.Floor(float64(b.Dy())/2+dy*size/(2*radius))) + b.Min.Y
					if fast != nil {
						c := fast.RGBA64At(sx, sy)
						r, g, b2, a = uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)
					} else {
						r, g, b2, a = src.At(sx, sy).RGBA()
					}
				}
				red += r + bgr*(65535-a)/65535
				green += g + bgg*(65535-a)/65535
				blue += b2 + bgb*(65535-a)/65535
			}
			out.Pix[i], out.Pix[i+1], out.Pix[i+2] = byte(red>>12), byte(green>>12), byte(blue>>12)
		}
	}
	return out
}

func decodeRGBA(data []byte) *image.RGBA {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	out, ok := decoded.(*image.RGBA)
	if !ok {
		out = image.NewRGBA(decoded.Bounds())
		draw.Draw(out, out.Bounds(), decoded, image.Point{}, draw.Src)
	}
	return out
}

func encodeBanner(img *image.RGBA) []byte {
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}

func smallPreview(src *image.RGBA) []byte {
	out := image.NewRGBA(image.Rect(0, 0, 724, 241))
	for y := 0; y < 241; y++ {
		for x := 0; x < 724; x++ {
			out.SetRGBA(x, y, src.RGBAAt(x*3+1, y*3+1))
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 90}) != nil {
		return nil
	}
	return buf.Bytes()
}

func (b *Bot) GreetingPreviews(ctx context.Context, guild string) map[string]Greeting {
	b.sampleOnce.Do(func() {
		b.s.State.RLock()
		user := b.s.State.User
		b.s.State.RUnlock()
		avatar := fetchPortrait(ctx, user)
		renderMu.Lock()
		defer renderMu.Unlock()
		base := greeting("welcome", "")
		b.sampleBanner = base.Banner
		if avatar != nil {
			if img := base.portrait(avatar); img != nil {
				b.samplePreview = smallPreview(img)
				if data := encodeBanner(img); data != nil {
					b.sampleBanner = data
				}
				return
			}
		}
		if img := decodeRGBA(base.Banner); img != nil {
			b.samplePreview = smallPreview(img)
		}
	})
	w, g := greeting("welcome", guild), greeting("goodbye", guild)
	w.Banner, g.Banner = b.sampleBanner, b.sampleBanner
	w.Preview, g.Preview = b.samplePreview, b.samplePreview
	return map[string]Greeting{"welcome": w, "goodbye": g}
}
