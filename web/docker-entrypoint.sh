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

exec nginx -g 'daemon off;'
