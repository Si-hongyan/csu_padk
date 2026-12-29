# Private state is decrypted only into the mode-700 RAM directory.
same_file(){
 if which cmp >/dev/null 2>&1; then cmp -s "$1" "$2"; return $?; fi
 a=$(openssl dgst -sha256 <"$1") && b=$(openssl dgst -sha256 <"$2") && [ -n "$a" ] && [ "$a" = "$b" ]
}
flash(){
 /sbin/mtd_storage.sh save >flash.log 2>&1 && grep -Eq 'Done\.|Storage hash is not changed, skip write' flash.log
}
# Split key storage is opt-in. Never fall back when the medium is missing.
keydir(){
 kd=$base
 if [ -f "$base/external" ]; then
  read -r medium <"$root/key-store" || return 1
  case "$medium" in /*) ;; *) return 1;; esac
  [ ! -L "$medium" ] && [ "$(stat -c %u:%a "$medium")" = "$owner:700" ] || return 1
  kd="$medium/${base##*/}"
  [ ! -L "$kd" ] || return 1
 fi
}
unseal(){
 keydir || return 1
 sed -n '1p' "$1" | openssl base64 -d -A >signature || return 1
 sed -n '2p' "$1" | openssl base64 -d -A >cipher || return 1
 openssl dgst -sha256 -verify "$base/verify.pem" -signature signature cipher >/dev/null 2>&1 || return 1
 openssl enc -d -aes-256-cbc -pbkdf2 -pass "file:$kd/secret" -in cipher -out "$2" 2>/dev/null
}
seal(){
 keydir || return 1
 openssl enc -aes-256-cbc -salt -pbkdf2 -pass "file:$kd/secret" -in "$1" -out cipher || return 1
 openssl dgst -sha256 -sign "$kd/sign.pem" -out signature cipher || return 1
 {
  openssl base64 -A -in signature && echo &&
  openssl base64 -A -in cipher && echo
 } >sealed || return 1
 unseal sealed restored || return 1
 [ "$(openssl dgst -sha256 < restored)" = "$(openssl dgst -sha256 < "$1")" ] || return 1
 cat sealed >"$base/vault.next" && mv "$base/vault.next" "$base/${2:-vault}"
}
commit(){
 seal "$1" && mv "$1" account && dirty=1
}
load_account(){
 [ -s "$base/vault" ] && unseal "$base/vault" restored && mv restored account
}
