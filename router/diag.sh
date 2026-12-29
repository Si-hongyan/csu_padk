# Only fixed event names, finite classifications and numeric codes are accepted.
# The parent owns the per-installation lock. Diagnostics must never affect execution.
diag(){
 (
  dir=$1; shift
  case "$dir" in */[1-9]) ;; *) exit 0;; esac
  [ -d "$dir" ] && [ ! -L "$dir" ] || exit 0
  f="$dir/diagnostic.log"
  [ ! -L "$f" ] && [ ! -L "$f.1" ] || exit 0
  case "$*" in *[!a-zA-Z0-9_=.:,\ -]*) exit 0;; esac
  if [ -f "$f" ] && [ "$(stat -c %s "$f")" -ge 7900 ]; then mv -f "$f" "$f.1" || exit 0; fi
  printf '%s %.220s\n' "$(date '+%F %T')" "$*" >>"$f"
 ) 2>/dev/null || :
}
