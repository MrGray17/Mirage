# Mirage public website

`public/` contains the static landing page published by
`.github/workflows/website.yml` to GitHub Pages. The page needs no build step,
server, model credentials or third-party JavaScript dependencies.

Run a local preview from the repository root:

```bash
python3 -m http.server 4173 --directory website/public
```

Open `http://localhost:4173`. Installation commands and release notes are pinned
to v1.5.1. Keep the commands, compatibility notes, and screenshots consistent
when updating the release.

The approval walkthrough and hero graphic are clearly labelled illustrations.
Terminal captures are real and link to their provenance. The pointer lighting
and hero movement run only on devices with a fine, hovering pointer and without
a reduced-motion preference. They use one animation frame at a time, retain the
native cursor, and reset on scroll, blur, pointer exit and preference changes.

Pull requests validate syntax, local assets and navigation. Publication runs
only from `main`, using the `github-pages` environment and short-lived OIDC
credentials. No hosting tokens are stored in the repository.
