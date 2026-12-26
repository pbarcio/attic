#!/bin/sh
# image.sh [image]: starts the image the way the README says, as a demo, and lets it make a small picture of a photo and of a PDF.
# So whether everything in it works is seen on every kind of processor, not only whether it could be built.
set -eu
image=${1:-attic}; name=attic-try-$$; jar=$(mktemp); at=http://localhost:18081
trap 'docker rm -f $name >/dev/null; rm -f $jar' EXIT
docker run -d --name $name --read-only --cap-drop ALL --security-opt no-new-privileges --memory 512m --pids-limit 200 -p 127.0.0.1:18081:8080 -e DEMO=on -e PUBLIC_URL=$at "$image" >/dev/null
for i in 1 2 3 4 5 6 7 8 9 10; do docker exec $name attic health 2>/dev/null && break; sleep 1; done
docker logs $name
ask() { curl -fsS -b $jar -c $jar "$@"; }
ask -X POST -H 'Content-Type: application/json' -d '{}' $at/api/demo >/dev/null
for f in 'Photos/Lake 2026/Morning at the lake.jpg' 'House/Lease 2026.pdf'; do
  ask -G --data-urlencode "path=$f" -d space=mine -o /tmp/$name.pic -w "$f: %{http_code} %{content_type} %{size_download} bytes\n" $at/api/thumb
  test "$(wc -c < /tmp/$name.pic)" -gt 500; rm -f /tmp/$name.pic
done
docker exec $name uname -m
