# Releasing core-lib

1. Write the `## vX.Y.Z — <date>` section in CHANGELOG.md (replace `unreleased`), including
   **For front ends** when the API changed. Commit it on `main`; CI must be green.
2. Tag and publish:

   ```bash
   git tag -a vX.Y.Z -m "core-lib vX.Y.Z"
   git push origin main vX.Y.Z
   awk '/^## vX.Y.Z/{f=1;next} /^## /{f=0} f' CHANGELOG.md > /tmp/notes.md
   gh release create vX.Y.Z --title "core-lib vX.Y.Z" --notes-file /tmp/notes.md
   ```

   `.github/workflows/release.yml` builds the five `core` CLI binaries from the tag, with a
   `.sha256` beside each, and attaches them once the release exists.

3. Move each front end onto it, in its own PR: `go get github.com/BrandonDedolph/core-lib@vX.Y.Z
   && go mod tidy`, and a line in that front end's changelog.

A tag is permanent: the Go module proxy caches it forever, so never move or delete one — fix
forward with the next patch version. Between releases a front end may pin a commit
(`go get …@<sha>`) while a change is in review.
