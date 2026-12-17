Memries for Windows (64-bit, Windows 10 or newer)

1. Install what it needs, from a terminal:

     winget install CaddyServer.Caddy
     winget install Gyan.FFmpeg
     winget install OliverBetz.ExifTool

   Caddy is required. Without FFmpeg videos are skipped, and without ExifTool
   dates cannot be corrected.

2. Double-click start.cmd, and open http://localhost:5988. The build is not
   signed, so Windows may warn first: More info, then Run anyway.

3. Click the gear, open Folders, add a folder and press Scan now.

The first start creates memries.yaml, with your Pictures folder as the place
photos can be added from. The catalog and thumbnails are in data\. To upgrade,
copy memries.yaml and data\ into the new folder.

There is no sign-in, and Memries answers this computer only. Before opening
it to a network, read docs/tinyauth.md on
https://github.com/neeohw/memries.

bin\ and lib\ include libvips and the libraries it uses, from MSYS2
(https://packages.msys2.org, which also has their source). Their licenses are
in licenses\.
