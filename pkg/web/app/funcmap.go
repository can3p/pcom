package app

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"time"

	"github.com/can3p/pcom/pkg/links"
	"github.com/can3p/pcom/pkg/markdown"
	"github.com/can3p/pcom/pkg/markdown/mdext/blocktags"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/types"
	"github.com/can3p/pcom/pkg/util"
	"github.com/can3p/pcom/pkg/util/date"
	"github.com/samber/lo"
)

var staticRoute = "/static"

// siteOf is the site the app serves, for absolute links.
func siteOf(d *Deps) links.Site {
	return links.Site{Root: d.Config.SiteRoot, MediaCDN: d.Config.MediaCDN}
}

// funcmap is the templates' helpers; devRoutes tells them whether the /dev
// pages exist.
func funcmap(staticAsset StaticAssetFunc, site links.Site, devRoutes bool) template.FuncMap {
	markdown := func(view types.HTMLView) func(s string, add ...string) template.HTML {
		return func(s string, add ...string) template.HTML {
			return markdown.ToEnrichedTemplate(s, view, site.MediaReplacer, func(in string, add2 ...string) string {
				// ugly hack to handle cut links
				if in == "single_post_special" {
					args := []string{}
					args = append(args, add...)
					args = append(args, add2...)

					return links.Link("post", args...)
				}

				return links.Link(in, add2...)
			})
		}
	}

	return template.FuncMap{
		"static_asset": staticAsset,

		"link": links.Link,

		"abslink": site.Abs,

		// avatar_url is the address of a user's profile picture, empty
		// when they have none
		"avatar_url": site.Avatar,

		// avatar is a user's picture at a named size, or their initial
		"avatar": func(u *model.User, size string) template.HTML {
			return avatarHTML(site, u, size)
		},

		"dev_routes": func() bool { return devRoutes },

		"renderHumanTime": func(t time.Time, user *model.User) template.HTML {
			return date.RenderTimeHTML(t, user, time.Now())
		},

		"renderDate": func(t time.Time, user *model.User) template.HTML {
			return date.RenderDateHTML(t, user, time.Now())
		},

		"timeVal": func(t *time.Time) time.Time {
			return lo.FromPtr(t)
		},

		"toMap": func(args ...any) map[string]any {
			if len(args)%2 != 0 {
				panic("toMap got uneven number of arguments")
			}

			out := map[string]any{}

			idx := 0

			for idx+1 < len(args) {
				k := args[idx].(string)

				out[k] = args[idx+1]
				idx += 2
			}

			return out
		},

		// we could do a parameter, but this way we get a free type check
		"markdown_single_post":  markdown(types.ViewSinglePost),
		"markdown_feed":         markdown(types.ViewFeed),
		"markdown_edit_preview": markdown(types.ViewEditPreview),
		"markdown_comment":      markdown(types.ViewComment),
		"markdown_profile":      markdown(types.ViewProfile),
		"markdown_article":      markdown(types.ViewArticle),

		// the editor's title prompt shows it as the placeholder
		"block_tag_default_title": blocktags.DefaultTitle,

		"tzlist": func() []string {
			return util.TimeZones
		},
	}
}

// StaticAssetFunc resolves a frontend asset name to its URL.
type StaticAssetFunc func(n string) string

// readStaticManifest reads dist/manifest.json, relative to the process cwd:
// each asset's name and its path under dist.
func readStaticManifest() (map[string]string, error) {
	manifest, err := os.ReadFile("dist/manifest.json")
	if err != nil {
		return nil, err
	}

	files := map[string]string{}

	return files, json.Unmarshal(manifest, &files)
}

// LoadStaticManifest reads dist/manifest.json, relative to the process cwd.
func LoadStaticManifest(staticCDN string) StaticAssetFunc {
	files, err := readStaticManifest()
	if err != nil {
		panic(err)
	}

	return func(n string) string {
		path, ok := files[n]

		if !ok {
			panic(fmt.Sprintf("asset [%s] is not defined", n))
		}

		prefix := staticRoute

		if staticCDN != "" {
			prefix = staticCDN
		}

		return fmt.Sprintf("%s/%s", prefix, path)
	}
}
