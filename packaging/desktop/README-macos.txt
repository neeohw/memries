Memries for macOS (Apple silicon, macOS 15 or newer)

1. Install what it needs, with Homebrew (https://brew.sh):

     brew install vips ffmpeg exiftool caddy

2. The build is not signed by Apple, so macOS blocks it after a download.
   Allow this folder, from a terminal in it:

     xattr -dr com.apple.quarantine .

3. Start it, and open http://localhost:5988:

     ./start.sh

4. Click the gear, open Folders, add a folder and press Scan now.

The first start creates memries.yaml, with your Pictures folder as the place
photos can be added from. The catalog and thumbnails are in data/. To upgrade,
copy memries.yaml and data/ into the new folder.

There is no sign-in, and Memries answers this computer only. Before opening
it to a network, read docs/tinyauth.md on
https://github.com/neeohw/memries.
