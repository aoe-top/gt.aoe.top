package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type pageInfo struct {
	Title, Description, Image, Canonical, Heading string
	NoIndex                                       bool
	Works                                         []Work
	Work                                          *Work
	Releases                                      []Release
	IsDownload                                    bool
}

var metadata = template.Must(template.New("head").Parse(`<title>{{.Title}}</title>
<meta name="description" content="{{.Description}}">
<meta property="og:type" content="website">
<meta property="og:locale" content="zh_CN">
<meta property="og:site_name" content="GlossTrainer">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
{{if .Canonical}}<meta property="og:url" content="{{.Canonical}}"><link rel="canonical" href="{{.Canonical}}">{{end}}
{{if .Image}}<meta property="og:image" content="{{.Image}}">{{end}}
{{if .NoIndex}}<meta name="robots" content="noindex">{{end}}`))

// These links and summaries are visible to search engines and readers without JavaScript.
var fallbackPage = template.Must(template.New("content").Parse(`<main><h1>{{.Heading}}</h1><p>{{.Description}}</p>
<nav aria-label="网站导航"><a href="/">首页</a> · <a href="/works">作品列表</a> · <a href="/downloads">下载中心</a></nav>
{{if .Work}}<article><h2>{{.Work.Title}}</h2><p>{{.Work.Description}}</p>
{{range .Work.Features}}<p>{{.}}</p>{{end}}
{{if .IsDownload}}<ul>{{range .Releases}}<li><a href="/api/downloads/{{.ID}}">{{.Version}} 下载</a> {{.Notes}}</li>{{end}}</ul>
{{else}}<a href="/downloads/{{.Work.Slug}}">下载</a>{{end}}</article>{{end}}
{{if .Works}}<ul>{{range .Works}}<li><a href="{{if $.IsDownload}}/downloads/{{else}}/works/{{end}}{{.Slug}}">{{.Title}}</a> {{.Summary}}</li>{{end}}</ul>{{end}}</main>`))

func (s *site) page(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	info := pageInfo{Canonical: s.origin + path}
	status := http.StatusOK
	switch path {
	case "/", "/works", "/downloads":
		works, err := listWorks(r.Context(), s.db)
		if err != nil {
			s.fail(w, err)
			return
		}
		info.Works = works
		if path == "/" {
			info.Heading = "GlossTrainer 游戏内置修改器"
			info.Title = info.Heading + " · 官方网站"
			profile, err := readProfile(r.Context(), s.db)
			if err != nil {
				s.fail(w, err)
				return
			}
			info.Description = profile.HeroDescription
			info.Image = profile.HeroImage
			if strings.HasPrefix(info.Image, "/") {
				info.Image = s.origin + info.Image
			}
		} else if path == "/works" {
			info.Heading = "作品列表"
			info.Title = "作品列表 · GlossTrainer 游戏内置修改器"
			info.Description = "按游戏名称和分类浏览 GlossTrainer 作品，查看功能、截图和使用说明。"
		} else {
			info.IsDownload = true
			info.Heading = "下载中心"
			info.Title = "下载中心 · GlossTrainer 游戏内置修改器"
			info.Description = "获取各游戏修改器的正式发布包，查看版本记录与更新说明。"
		}
	default:
		section, slug, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		if ok && (section == "works" || section == "downloads") && slug != "" && !strings.Contains(slug, "/") {
			d, err := workDetail(r.Context(), s.db, slug, "", false)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				s.fail(w, err)
				return
			}
			if err == nil {
				info.Work = &d.Work
				info.Releases = d.Releases
				info.Description = d.Work.Summary
				info.Heading = d.Work.Title + " 内置修改器"
				info.IsDownload = section == "downloads"
				if info.IsDownload {
					info.Heading += "下载"
				}
				info.Title = info.Heading + " · GlossTrainer"
				if img, err := url.Parse(d.Work.Cover); err == nil && d.Work.Cover != "" {
					switch {
					case img.Scheme == "https":
						info.Image = img.String()
					case strings.HasPrefix(img.Path, "/media/"):
						info.Image = s.origin + img.Path
					}
				}
				break
			}
		}
		status = 404
		info = pageInfo{Title: "页面不存在 · GlossTrainer", Heading: "页面不存在", Description: "可返回作品列表，查找已发布的游戏修改器。", NoIndex: true}
	}
	var head, body bytes.Buffer
	if err := metadata.Execute(&head, info); err != nil {
		s.fail(w, err)
		return
	}
	if err := fallbackPage.Execute(&body, info); err != nil {
		s.fail(w, err)
		return
	}
	html := strings.Replace(s.index, "<!--site-meta-->", head.String(), 1)
	html = strings.Replace(html, `<div id="root"></div>`, `<div id="root"><noscript>`+body.String()+`</noscript></div>`, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(html))
}

func (s *site) sitemap(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	doc := struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []entry  `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, path := range []string{"/", "/works", "/downloads"} {
		doc.URLs = append(doc.URLs, entry{Loc: s.origin + path})
	}
	works, err := listWorks(r.Context(), s.db)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, work := range works {
		for _, prefix := range []string{"/works/", "/downloads/"} {
			doc.URLs = append(doc.URLs, entry{Loc: s.origin + prefix + url.PathEscape(work.Slug), LastMod: work.UpdatedAt.UTC().Format(time.DateOnly)})
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(doc)
}
