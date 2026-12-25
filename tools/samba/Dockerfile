# A server with shared folders, to try Attic's side of it out against. Only for tests: the password is known.
FROM alpine:3
RUN apk add --no-cache samba && adduser -D -H sam && printf 'correct horse ü\ncorrect horse ü\n' | smbpasswd -s -a sam && \
  echo 'sam = "sam smith"' > /etc/samba/names && \
  mkdir -p "/srv/media/Füße & Hände" /srv/media/deep/er /srv/private && \
  echo one > "/srv/media/Füße & Hände/ä.txt" && echo two > "/srv/media/Füße & Hände/two words.txt" && echo three > /srv/media/deep/er/x.txt && echo note > /srv/private/note.txt && \
  head -c 60000000 /dev/urandom > /srv/media/big.bin && chmod -R a+rX /srv && chown -R sam /srv/private && chmod 700 /srv/private
COPY smb.conf /etc/samba/smb.conf
CMD echo "127.0.0.1 $(hostname)" >> /etc/hosts && exec smbd --foreground --no-process-group --debug-stdout --debuglevel=1 # without a name it waits for one
