#!/bin/sh
set -eu

user_key=${USER_KEY:-${CLEARML_WEB_USER_KEY:-EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP}}
user_secret=${USER_SECRET:-${CLEARML_WEB_USER_SECRET:-XhkH6a6ds9JBnM_MrahYyYdO-wS2bqFSm8gl-V0UZXH26Ydd6Eyi28TeBEoSr6Z3Bes}}
company_id=${COMPANY_ID:-${CLEARML_WEB_COMPANY_ID:-d1bd92a3b039400cbafc60a7a5b1e52b}}

json_escape() {
  printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g'
}

umask 077
cat > /tmp/clearml-credentials.json <<EOF
{"userKey":"$(json_escape "$user_key")","userSecret":"$(json_escape "$user_secret")","companyID":"$(json_escape "$company_id")"}
EOF

# nginx.conf hard-codes the compose service names; chart Service names differ per release.
api_upstream=${CLEARML_WEB_API_UPSTREAM:-apiserver:8008}
files_upstream=${CLEARML_WEB_FILES_UPSTREAM:-fileserver:8081}
for v in "$api_upstream" "$files_upstream"; do
  case "$v" in *[!A-Za-z0-9.:_-]*|'') echo "invalid upstream: $v" >&2; exit 1 ;; esac
done
sed -e "s#http://apiserver:8008/#http://${api_upstream}/#" \
    -e "s#http://fileserver:8081/#http://${files_upstream}/#" \
    /etc/nginx/nginx.conf > /tmp/nginx.conf

exec nginx -c /tmp/nginx.conf -g 'daemon off;'
