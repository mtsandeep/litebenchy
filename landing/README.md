# Landing site

Static site for <https://litebenchy.e4dx.com>.

- `index.html` — minimal homepage.
- `docs.html` — quick start, flags, auth, report guide, and benchmark fixtures.
- `assets/site.css` — shared styling.

No build step or framework. Preview locally:

```powershell
python -m http.server 8080 --directory landing
# http://127.0.0.1:8080
```

Publish by serving this folder at the site root. Keep `index.html` as the default document and
`docs.html` as the docs page. The two pages use relative links, so they work from any static host.
