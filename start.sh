#!/bin/sh
set -eu
umask 077
: "${BLOG_ADMIN:?missing BLOG_ADMIN}" "${BLOG_ADMIN_ID:?missing BLOG_ADMIN_ID}"
case "$BLOG_ADMIN_ID" in ''|*[!0-9]*) exit 1;; esac
test "$BLOG_ADMIN_ID" -gt 0
mkdir -p /srv/logs /root/.ssh
cp /run/secrets/deploy_key /root/.ssh/key
chmod 600 /root/.ssh/key
export GIT_SSH_COMMAND='ssh -i /root/.ssh/key -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o HostKeyAlias=github.com -o HostName=ssh.github.com -p 443 -o ConnectTimeout=15'
repo=git@github.com:bingjiaqin/bing16.git
dir=/root/bing16
if [ ! -d "$dir/.git" ]; then
    git clone --branch main --single-branch "$repo" "$dir"
fi
test "$(git -C "$dir" remote get-url origin)" = "$repo"
test "$(git -C "$dir" branch --show-current)" = main
git -C "$dir" config user.name "$BLOG_ADMIN"
git -C "$dir" config user.email "$BLOG_ADMIN_ID+$BLOG_ADMIN@users.noreply.github.com"
exec /usr/local/bin/api
