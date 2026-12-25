#!/bin/sh
# Pictures of the mockups, with the browser of the Playwright image
docker run --rm --init --network none -v "$(dirname "$(readlink -f "$0")")":/d mcr.microsoft.com/playwright:v1.63.0-noble sh -c '
B=$(ls /ms-playwright/chromium_headless_shell-*/*/chrome-headless-shell | head -1)
s(){ timeout -k 2 12 "$B" --no-sandbox --allow-file-access-from-files --hide-scrollbars --force-device-scale-factor=2 --window-size=$2 --screenshot=/d/out/$1.png file:///d/out/$1.html >/dev/null 2>&1; }
s 1-home 1440,960; s 2-share 1440,960; s 3-document 1440,1130; s 4-server 1440,900; s 5-public 1100,720; s 6-iphone 1760,930; ls -la /d/out/*.png'
