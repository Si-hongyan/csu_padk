#!/bin/sh
# Single run. Read private JSON from stdin. Only "submit" can send a check-in.
# Ported from csu_dk: building cache, three-point location, jitter, PA/LX shifts
# and the lx=3 "other" check-in path.
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C TZ=CST-8
root=$(cd "$(dirname "$0")" && pwd)
stop(){ echo "$2"; exit "$1"; }
mode=${1:-status}
case $mode in status|submit) ;; *) stop 2 'usage: dk.sh [status|submit] < session.json';; esac
today=$(date +%F)
out=${2:-}
run_day=${3:-$today}
if [ "$mode" = submit ]; then case "$out" in */[1-9]) [ -d "$out" ] || exit 2;; *) exit 2;; esac; fi
[ -z "$out" ] || [ -d "$out" ] || exit 2
. "$root/diag.sh"
phase=initial
if [ "$mode" = status ]; then phase=status; fi
in=dk-in
update='{}'
set_update(){ update=$(printf '%s' "$update" | jq -ce --arg k "$1" --argjson v "$2" '. + {($k):$v}') || exit 1; }
cleanup(){ rm -f "$in"; if [ -n "$out" ]; then printf '%s\n' "$update" >"$out/update" || :; fi; }
trap cleanup EXIT
cat >"$in"

# Only a verified school login form and an explicit false permit one submission.
# Parse credentials and optional fields in a single jq process.
fields=$(jq -er '
 select((.token|strings|test("^[A-Za-z0-9._~+/=-]+$")) and (.key|strings|test("^[a-fA-F0-9]{16}$"))) |
 .token,.key,(.kind//"PA"|if .=="PA" or .=="LX" then . else "invalid" end),
 ((.lx//""|tostring) as $l | if ($l|test("^[0-9]{1,2}$")) then $l else "" end),
 (.location|if type=="object" and (.jd|type)=="number" and (.wd|type)=="number" and (.jd|fabs)<=180 and (.wd|fabs)<=90 then "\(.jd) \(.wd)" else " " end),
 (if (.dkdz|type)=="string" then .dkdz|gsub("^\\s+|\\s+$";"")|gsub("[\\r\\n]";" ") else "" end),"END"' "$in") || stop 3 '需要重新同步会话'
{
 read -r token && read -r key && read -r kind && read -r lx && read -r P_JD P_WD || stop 3 '凭据无效'
 IFS= read -r dkdz || dkdz=""
} <<EOF
$fields

EOF
unset fields
case "$kind" in PA|LX) ;; *) stop 2 '类型无效';; esac
P_JSON=''
if [ -n "$P_JD" ]; then P_JSON="{\"jd\":$P_JD,\"wd\":$P_WD}"; fi

hex(){
 awk 'BEGIN{s="ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"}
 {n=v=0;for(i=1;i<=length;i++){x=index(s,substr($0,i,1))-1;if(x<0)break
 v=v*64+x;n+=6;if(n>=8){n-=8;p=(n==4?16:n==2?4:1);printf "%02x",int(v/p);v=v%p}}}'
}

# School API call. Response is normalized to {auth:true} or {code,data,message}.
call(){
 enc=$(printf '%s' "$2" | openssl enc -provider legacy -des-ecb -K "$key" -a -A) || return 1
 body=$(printf '%s\n' "$enc" | hex) || return 1
 [ -n "$body" ] || return 1
 transport=0
 wire=$(printf 'Authorization: %s\ntoken: %s\n' "$token" "$token" |
 curl -q -sS -w "\n%{http_code}\n" --max-time 20 --noproxy '*' -H @- -H 'deviceType: 4' -H 'AppCode: znzhxgpt' \
  -H 'Content-Type: application/json; charset=utf-8' --data-binary "$body" \
  "https://zhxg.csu.edu.cn/znzhxgpt/qxj/qxj-padkglxx/$1") || transport=$?
 nl_char='
'
 http=${wire##*"$nl_char"}
 case "$http" in [0-9][0-9][0-9]) ;; *) http=000;; esac
 case "$1" in xspadk) endpoint=submit;; queryKqDkbc) endpoint=status;; jcqqwzsjsfndk) endpoint=location;; *) endpoint=history;; esac
 event="phase=$phase api=$endpoint curl=$transport http=$http"
 if [ "$transport" -ne 0 ]; then
  diag "$out" "$event result=transport"
  return 1
 fi
 case "$http" in
  401|403) diag "$out" "$event result=auth"; echo '{"auth":true}'; return 0;;
  200) ;;
  *) diag "$out" "$event result=http"; return 1;;
 esac
 if [ -z "${wire%"$nl_char"*}" ]; then diag "$out" "$event result=empty_response"; return 1; fi
 # First line is strictly allowlisted diagnostic metadata. Second stays private.
 decoded=$(printf '%s' "${wire%"$nl_char"*}" | jq -cser '
  select(length==1)|.[0]|select(type=="object")|
  ((.code//"")|tostring) as $c |
  ((.message//.msg//"")|tostring) as $m |
  ($c=="401" or $c=="403" or ($c=="203" and ($m|test("未登[录陆]")))) as $auth |
  (if $auth then "auth" elif ($m|test("重复|已打卡")) then "duplicate"
   elif ($m|test("位置|范围|距离")) then "location"
   elif ($m|test("时间|时段|班次")) then "schedule"
   elif ($m|test("频繁|限流")) then "rate_limit"
   elif $m=="" then "none" else "other" end) as $reason |
  (if (has("data")|not) then "missing" elif (.data|type)=="boolean" then (.data|tostring)
   elif .data==1 then "one" elif .data==0 then "zero" else (.data|type) end) as $shape |
  (if (.data|type)!="object" then "na"
   elif .data.sfmdk==true or .data.sfmdk==1 then "free"
   elif .data.sfydk==true or .data.sfydk==1 then "done"
   elif .data.sfydk==false or .data.sfydk==0 then "not_done" else "na" end) as $state |
  ("biz="+(if ($c|test("^-?[0-9]{1,5}$")) then $c else "other" end)+" data="+$shape+" state="+$state+" reason="+$reason),
  (if $auth then {auth:true} else {code:$c,data:.data,message:$m} end)' 2>/dev/null) || {
   diag "$out" "$event result=invalid_response"; return 1
  }
 case "$decoded" in *"$nl_char"*) ;; *) diag "$out" "$event result=empty_response"; return 1;; esac
 meta=${decoded%%"$nl_char"*}
 case "$endpoint:$meta" in location:biz=200*|history:biz=200*) ;; *) diag "$out" "$event $meta";; esac
 printf '%s\n' "${decoded#*"$nl_char"}"
}

shift_for(){ case "$1" in 2) echo LX;; *) echo PA;; esac; }

remember_lx(){
 nl=$1
 case $nl in ''|[0-9]|[0-9][0-9]) ;; *) return 0;; esac
 [ -n "$nl" ] || return 0
 if [ "$nl" != "$lx" ]; then
  lx=$nl
  set_update lx "$(jq -cn --arg v "$nl" '$v')"
 fi
 case $lx in 2) nd=LX;; *) nd=PA;; esac
 if [ "$nd" != "$kind" ]; then
  kind=$nd
  set_update kind "$(jq -cn --arg v "$nd" '$v')"
 fi
}

resp_auth(){ printf '%s' "$1" | jq -e '.auth==true' >/dev/null 2>&1; }
resp_code(){ printf '%s' "$1" | jq -r '.code // ""'; }

# Query status using the saved type, following csu_dk's lx discovery and
# alternate-shift fallback rules. Sets R_STAT, DKLB and Q_RC.
DKLB=PA
if [ -n "$lx" ]; then DKLB=$(shift_for "$lx"); elif [ "$kind" = LX ]; then DKLB=LX; fi
rq_status(){
 p=$(jq -nc --arg k "$1" '{paramsData:{dklb:$k}}') || return 3
 R_STAT=$(call queryKqDkbc "$p") || return 3
 return 0
}
query_status(){
 Q_RC=0; Q_MSG=''
 rq_status "$DKLB" || { Q_RC=3; Q_MSG='查询失败，请检查网络或重新认证'; return 0; }
 if resp_auth "$R_STAT"; then Q_RC=7; return 0; fi
 qc=$(resp_code "$R_STAT")
 case $qc in
  200|331)
   nl=$(printf '%s' "$R_STAT" | jq -r 'if (.data?|type)=="object" then ((.data.lx // "")|tostring) else "" end')
   [ -z "$nl" ] || remember_lx "$nl"
   if [ -n "$lx" ]; then exp=$(shift_for "$lx"); else exp=$DKLB; fi
   if [ "$exp" != "$DKLB" ]; then
    DKLB=$exp
    rq_status "$DKLB" || { Q_RC=3; Q_MSG='查询失败，请检查网络或重新认证'; return 0; }
    if resp_auth "$R_STAT"; then Q_RC=7; return 0; fi
    nl=$(printf '%s' "$R_STAT" | jq -r 'if (.data?|type)=="object" then ((.data.lx // "")|tostring) else "" end')
    [ -z "$nl" ] || remember_lx "$nl"
   fi;;
  *)
   alt=PA; [ "$DKLB" = PA ] && alt=LX
   R_ORIG=$R_STAT; DKLB_ORIG=$DKLB
   R_ALT=""
   if rq_status "$alt"; then R_ALT=$R_STAT; else R_ALT=""; fi
   R_USE_ALT=0
   if [ -n "$R_ALT" ]; then
    if resp_auth "$R_ALT"; then R_USE_ALT=1
    else
     ac=$(resp_code "$R_ALT")
     case $ac in 200|331) R_USE_ALT=1;; esac
    fi
   fi
   if [ "$R_USE_ALT" = 1 ]; then
    R_STAT=$R_ALT; DKLB=$alt
    if resp_auth "$R_STAT"; then Q_RC=7; return 0; fi
    nl=$(printf '%s' "$R_STAT" | jq -r 'if (.data?|type)=="object" then ((.data.lx // "")|tostring) else "" end')
    [ -z "$nl" ] || remember_lx "$nl"
   else
    R_STAT=$R_ORIG; DKLB=$DKLB_ORIG
   fi;;
 esac
 return 0
}

# Building cache: learned entries override the bundled seed points.
seed=$root/buildings.json
learned=$root/private/buildings.learned.json

cacheable(){
 printf '%s' "$1" | jq -Rsre 'gsub("^\\s+|\\s+$";"") as $n | (($n|length)>0) and (($n|length)<=12) and (($n|test("租房|申报|地址"))|not)' >/dev/null 2>&1
}
lookup_building(){ # name -> "lon lat"
 nm=$(printf '%s' "$1" | jq -Rsr 'gsub("^\\s+|\\s+$";"")')
 [ -n "$nm" ] || return 1
 if [ -s "$learned" ]; then
  val=$(jq -r --arg n "$nm" 'select(type=="object")|.[$n]|select(type=="array" and length==2 and (.[0]|type)=="number" and (.[1]|type)=="number" and (.[0]|fabs)<=180 and (.[1]|fabs)<=90)|@tsv' "$learned" 2>/dev/null) || val=""
  if [ -n "$val" ]; then printf '%s\n' "$val"; return 0; fi
 fi
 val=$(jq -r --arg n "$nm" 'select(type=="object")|.points[$n]|select(type=="array" and length==2 and (.[0]|type)=="number" and (.[1]|type)=="number" and (.[0]|fabs)<=180 and (.[1]|fabs)<=90)|@tsv' "$seed" 2>/dev/null) || val=""
 [ -n "$val" ] || return 1
 printf '%s\n' "$val"
}
base_get(){ jq -er '.base|select(type=="array" and length==2 and (.[0]|type)=="number" and (.[1]|type)=="number" and (.[0]|fabs)<=180 and (.[1]|fabs)<=90)|@tsv' "$seed"; }
learn_building(){ # name lon lat
 nm=$(printf '%s' "$1" | jq -Rsr 'gsub("^\\s+|\\s+$";"")')
 cacheable "$nm" || return 0
 mkdir -p "$root/private"
 tmp="$learned.tmp"
 if [ -s "$learned" ] && jq -e 'type=="object"' "$learned" >/dev/null 2>&1; then
  jq -ce --arg n "$nm" --argjson lon "$2" --argjson lat "$3" '.[$n]=[$lon,$lat]' "$learned" >"$tmp" 2>/dev/null || return 1
 else
  jq -cn --arg n "$nm" --argjson lon "$2" --argjson lat "$3" '{($n):[$lon,$lat]}' >"$tmp" || return 1
 fi
 if [ -f "$learned" ] && same_file "$tmp" "$learned"; then rm -f "$tmp"; return 0; fi
 mv "$tmp" "$learned" || return 1
 [ -z "$out" ] || : >"$out/learned"
 return 0
}

# Decode a verdict exactly once. Never evaluate server text as shell code.
verdict_point(){
 payload=$(jq -nc --argjson jd "$1" --argjson wd "$2" --arg k "$3" '{paramsData:{jd:$jd,wd:$wd,dklb:$k}}') || return 3
 res=$(call jcqqwzsjsfndk "$payload") || { LOC_MSG='位置查询失败，请稍后重试'; return 3; }
 verdict=$(printf '%s' "$res" | jq -er '
 def clean: if type=="string" then gsub("[[:cntrl:]]";" ")|gsub("^\\s+|\\s+$";"") else "" end;
 if .auth==true then "AUTH"
 elif .code!="200" or (.data|type)!="object" then "ERROR"
 else .data |
 (if .canDk==true or .canDk==1 then "yes" else "no" end),
 (if (.pcMi|type)=="number" and .pcMi>=0 then (.pcMi|tostring) else "" end),
 (.yxMc|clean), ([(.msg|clean),(.reason|clean)]|map(select(length>0))|.[0]//""), "END" end') || return 3
 case "$verdict" in AUTH) return 7;; ERROR|'') LOC_MSG='学校接口没有返回定位判定，请稍后重试'; return 3;; esac
 {
  read -r V_OK && read -r V_PC && IFS= read -r V_NAME && IFS= read -r V_REASON && read -r endmark && [ "$endmark" = END ]
 } <<EOF || return 3
$verdict
EOF
}
check_point(){
 verdict_point "$@" || return $?
 if [ -z "$V_PC" ]; then LOC_MSG='学校接口没有返回定位距离，请稍后重试'; return 3; fi
}

# Three-point trilateration around start. Leave the final verdict in V_* for the caller.
locate_loop(){ # start_lon start_lat dklb
 l_lon=$1; l_lat=$2; l_dklb=$3; l_radius=3000; l_attempt=1
 while [ "$l_attempt" -le 3 ]; do
  idx=0
  for bearing in 0 120 240; do
   idx=$((idx+1))
   pts=$(geo_probe "$l_lon" "$l_lat" "$l_radius" "$bearing") || { LOC_MSG='无法计算探点位置，请稍后重试'; return 8; }
   read -r plon plat <<EOF
$pts
EOF
   crc=0; check_point "$plon" "$plat" "$l_dklb" || crc=$?
   [ "$crc" -eq 0 ] || return "$crc"
   pd=$V_PC
   case $idx in
    1) p1lon=$plon; p1lat=$plat; d1=$pd;;
    2) p2lon=$plon; p2lat=$plat; d2=$pd;;
    3) p3lon=$plon; p3lat=$plat; d3=$pd;;
   esac
  done
  solved=$(geo_solve "$p1lon" "$p1lat" "$p2lon" "$p2lat" "$p3lon" "$p3lat" "$d1" "$d2" "$d3" 2>/dev/null) || { LOC_MSG='三个探点重合了，无法测定坐标'; return 8; }
  read -r glon glat <<EOF
$solved
EOF
  crc=0; check_point "$glon" "$glat" "$l_dklb" || crc=$?
  [ "$crc" -eq 0 ] || return "$crc"
  pc=$V_PC
  if awk -v a="$pc" 'BEGIN{exit !(a<=50)}'; then
   L_LON=$glon; L_LAT=$glat
   return 0
  fi
  l_lon=$glon; l_lat=$glat
  l_radius=$(awk -v a="$d1" -v b="$d2" -v c="$d3" 'BEGIN{m=a;if(b<m)m=b;if(c<m)m=c;r=0.05*m;if(r<3000)r=3000;printf "%.12f",r}')
  l_attempt=$((l_attempt+1))
 done
 LOC_MSG='没能测定这个地址的位置，请稍后重试'
 return 8
}

# Prefer the shared entry, but a missing entry must not mask account coordinates.
cached_point(){
 if cacheable "$dkdz" && lookup_building "$dkdz"; then return 0; fi
 [ -n "$P_JSON" ] || return 1
 printf '%s %s\n' "$P_JD" "$P_WD"
}

save_location(){ # name lon lat saveflag(1=also save coord)
 nm=$(printf '%s' "$1" | jq -Rsr 'gsub("^\\s+|\\s+$";"")')
 if [ -n "$nm" ] && [ "$nm" != "$dkdz" ]; then
  dkdz=$nm
  set_update dkdz "$(jq -cn --arg v "$nm" '$v')"
 fi
 [ "${4:-0}" = 1 ] || return 0
 [ -n "${2:-}" ] && [ -n "${3:-}" ] || return 0
 np=$(jq -nc --argjson jd "$2" --argjson wd "$3" '{jd:$jd,wd:$wd}') || return 1
 if [ -n "$P_JSON" ] && printf '%s' "$P_JSON" | jq -e --argjson n "$np" '.==$n' >/dev/null 2>&1; then return 0; fi
 P_JSON=$np
 set_update location "$np"
}

accept_point(){
 SUB_JD=$1; SUB_WD=$2
 save_location "$V_NAME" "$1" "$2" "$3" || return 3
}
resolve_for_submit(){
 cached=$(cached_point) || cached=''
 tried=''
 if [ -n "$cached" ]; then
  read -r x y <<EOF
$cached
EOF
  tried="$x $y"
  verdict_point "$x" "$y" "$DKLB" || return $?
  if [ "$V_OK" = yes ]; then accept_point "$x" "$y" 1; return $?; fi
 fi
 base=$(base_get) || { LOC_MSG='楼栋种子文件缺失或损坏'; return 8; }
 read -r bx by <<EOF
$base
EOF
 if [ "$tried" != "$bx $by" ]; then verdict_point "$bx" "$by" "$DKLB" || return $?; fi
 if [ "$V_OK" = yes ] && [ -z "$V_PC" ]; then accept_point "$bx" "$by" 0; return $?; fi
 building=$V_NAME
 if [ -n "$building" ] && [ "$building" != "$dkdz" ] && cacheable "$building" && candidate=$(lookup_building "$building"); then
  read -r x y <<EOF
$candidate
EOF
  if [ "$tried" != "$x $y" ] && [ "$bx $by" != "$x $y" ]; then
   verdict_point "$x" "$y" "$DKLB" || return $?
   if [ "$V_OK" = yes ]; then accept_point "$x" "$y" 1; return $?; fi
  fi
 fi
 locate_loop "$bx" "$by" "$DKLB" || return $?
 if [ "$V_OK" != yes ]; then
  LOC_MSG="位置校验未通过：${V_REASON:-—}（距 ${V_NAME:-?} ${V_PC:-?} 米）"
  [ "$ELX" != 2 ] || LOC_MSG="$LOC_MSG；留校学生外出时请在学校 App 申请外出打卡"
  return 8
 fi
 [ -n "$V_NAME" ] || V_NAME=$building
 accept_point "$L_LON" "$L_LAT" 1 || return 3
 if [ -n "$V_NAME" ]; then learn_building "$V_NAME" "$L_LON" "$L_LAT" || :; fi
 return 0
}

jitter_radius(){
 jr=${CSU_V3_JITTER_METERS:-50}
 case $jr in ''|*[!0-9]*) jr=50;; esac
 [ "$jr" -le 300 ] || jr=300
 printf '%s\n' "$jr"
}

# Try up to two validated random points within 50 m by default. Any transport
# or verdict failure falls back to the exact (already validated) coordinate.
jitter_valid(){ # lon lat dklb -> "lon lat"
 jr=$(jitter_radius)
 if [ "$jr" -le 0 ]; then printf '%s %s\n' "$1" "$2"; return 0; fi
 ji=0
 while [ "$ji" -lt 2 ]; do
  ji=$((ji+1))
  ju=$(openssl rand -hex 4) || break
  jv=$(openssl rand -hex 4) || break
  jpt=$(geo_scatter "$1" "$2" "$jr" "$ju" "$jv") || continue
  read -r jlon jlat <<EOF
$jpt
EOF
  crc=0; verdict_point "$jlon" "$jlat" "$3" || crc=$?
  if [ "$crc" -eq 7 ]; then return 7; fi
  if [ "$crc" -eq 0 ] && [ "$V_OK" = yes ]; then
   printf '%s %s\n' "$jlon" "$jlat"; return 0
  fi
 done
 printf '%s %s\n' "$1" "$2"; return 0
}

recent_dz(){
 p=$(jq -nc --arg d "$today" '{paramsData:{rq:$d,dklb:"PA"}}') || return 0
 r=$(call queryPadkKqAyListByXh "$p") || return 0
 printf '%s' "$r" | jq -e '.code=="200"' >/dev/null 2>&1 || return 0
 first="${today%??}-01"
 printf '%s' "$r" | jq -r --arg today "$today" --arg first "$first" '
  if (.data?|type)!="object" then "" else
   ((.data.bykq // []) | map(select(type=="object" and (.dz|type)=="string" and (.dz|length)>0 and (.rq|type)=="string" and .rq >= $first and .rq <= $today)) | sort_by(.rq) | last | .dz) // ""
  end'
}

submit_point(){ # jd wd name dkbc
 dwsj=${FWSJ:-}
 case $dwsj in ''|*[!0-9]*) dwsj=$(date +%s)000;; esac
 req=$(jq -nc --argjson jd "$1" --argjson wd "$2" --arg b "$4" --arg a "$3" --arg n "${DKNONCE:-}" --argjson dwsj "$dwsj" '{jd:$jd,wd:$wd,dkbc:$b,dkdz:$a,dksf:"湖南省",dkcs:"长沙市",dkNonce:$n,accuracy:10,dwsj:$dwsj,dwly:"navigator",wxCode:""}') || stop 6 '提交未确认，请在校方页面核实'
 [ "$(date +%F)" = "$run_day" ] && [ "$today" = "$run_day" ] || stop 6 '日期变化，停止提交'
 phase=submit
 res=$(call xspadk "$req") || stop 6 '提交通信异常或响应无效，下轮重新查询'
 ack=$(printf '%s' "$res" | jq -er 'if .auth then "auth" elif .code=="200" then "check" elif (.code|test("^-?[0-9]{1,5}$")) then .code else "invalid" end') || ack=invalid
 case "$ack" in
  check) ;;
  auth) stop 6 '提交时认证失效，下轮重新查询';;
  invalid) stop 6 '提交响应缺少有效业务码，下轮重新查询';;
  *) stop 6 "提交接口返回业务码 $ack，下轮重新查询";;
 esac
 # Acknowledgement is not evidence of attendance. Check once even for null/false.
 phase=confirm
 rq_status "$DKLB" || stop 6 '提交后即时回查通信异常，下轮重新查询'
 result=$(printf '%s' "$R_STAT" | jq -er '
  if .auth then "auth" elif .code!="200" then "error"
  elif (.data|type)!="object" then "invalid"
  elif .data.sfmdk==true or .data.sfmdk==1 then "free"
  elif .data.sfydk==true or .data.sfydk==1 then "done"
  elif .data.sfydk==false or .data.sfydk==0 then "not_done" else "invalid" end') || result=invalid
 diag "$out" "phase=confirm verdict=$result"
 case "$result" in
  done) echo '校方已确认打卡';;
  free) echo '今日免打卡';;
  auth) stop 6 '即时回查认证失效，下轮重新查询';;
  not_done) stop 6 '即时回查仍显示未打卡，下轮重新查询';;
  error) stop 6 '即时回查业务异常，下轮重新查询';;
  *) stop 6 '即时回查状态缺失，下轮重新查询';;
 esac
 exit 0
}

# --- run the status query and follow the school's current type ---------------
query_status
case $Q_RC in
 7) stop 7 '会话失效';;
 3) stop 3 "${Q_MSG:-查询失败，请检查网络或重新认证}";;
esac
summary=$(printf '%s' "$R_STAT" | jq -er --arg a "$lx" '
 if .code=="331" then "none"
 elif .code!="200" then "error"
 elif (.data|type)!="object" then "wait"
 else .data |
 if .sfmdk==true or .sfmdk==1 then "free"
 elif .sfydk==true or .sfydk==1 then "done"
 elif (.sfydk==false or .sfydk==0) and (.kdk==true or .kdk==1) and ((.dkbc|type)=="string" or (.dkbc|type)=="number") and (.dkbc|tostring|test("[^[:space:]]"))
 then "ready", (if (.lx//""|tostring)=="" then $a else .lx|tostring end), (.dkbc|tostring), ((.dkNonce//"")|tostring), ((.fwqsj//0)|tostring)
 else "wait" end end') || stop 3 '查询失败'
{
 read -r outcome
 case "$outcome" in
  none) stop 5 '暂无打卡任务';;
  error) stop 3 '查询失败，请检查网络或重新认证';;
  free) echo '今日免打卡'; exit 0;;
  done) echo '今日已打卡'; exit 0;;
  ready) if [ "$mode" = status ]; then echo '目前可打卡，未提交'; exit 0; fi
   read -r ELX || stop 5 '班次无效'
   read -r shiftid || shiftid=""
   read -r DKNONCE || DKNONCE=""
   read -r FWSJ || FWSJ=""
   [ -n "$shiftid" ] || stop 5 '班次无效'
   case "${FWSJ:-}" in ''|*[!0-9]*) FWSJ=$(date +%s)000;; esac;;
  *) stop 5 '当前不可打卡或状态未知';;
 esac
} <<EOF
$summary
EOF

# Only reached for an eligible submission, never during a status query.
. "$root/geo.sh"
. "$root/vault.sh"

# lx=3: no location check. Use recent month's latest valid place, or 中南大学;
# coordinates come from the shared cache/account/base, then unvalidated scatter.
if [ "$ELX" = 3 ]; then
 other_coord=$(cached_point) || other_coord=""
 if [ -n "$other_coord" ]; then
  read -r ojd owd <<EOF
$other_coord
EOF
 else
  obase=$(base_get) || { LOC_MSG='楼栋种子文件缺失或损坏'; stop 8 "$LOC_MSG"; }
  read -r ojd owd <<EOF
$obase
EOF
  save_location "" "$ojd" "$owd" 1
 fi
 ojr=$(jitter_radius)
 sjd=$ojd; swd=$owd
 if [ "$ojr" -gt 0 ]; then
  ou=$(openssl rand -hex 4) || ou=""
  ov=$(openssl rand -hex 4) || ov=""
  if [ -n "$ou" ] && [ -n "$ov" ]; then
   opt=$(geo_scatter "$ojd" "$owd" "$ojr" "$ou" "$ov") || opt=""
   if [ -n "$opt" ]; then
    read -r sjd swd <<EOF
$opt
EOF
   fi
  fi
 fi
 oname=$(recent_dz) || oname=""
 [ -n "$oname" ] || oname='中南大学'
 submit_point "$sjd" "$swd" "$oname" "$shiftid"
fi

# Normal PA/LX path: cached/resolved coordinate -> jitter-validated -> submit.
crc=0; resolve_for_submit || crc=$?
case $crc in
 0) ;;
 7) stop 7 '会话失效';;
 3) stop 3 "${LOC_MSG:-位置查询失败，请稍后重试}";;
 8) stop 8 "${LOC_MSG:-位置校验未通过，请本人核实}";;
 *) stop 8 "${LOC_MSG:-位置校验未通过，请本人核实}";;
esac
jrc=0; jpt=$(jitter_valid "$SUB_JD" "$SUB_WD" "$DKLB") || jrc=$?
if [ "$jrc" -eq 7 ]; then stop 7 '会话失效'; fi
[ "$jrc" -eq 0 ] || stop 3 '位置校验失败'
read -r sjd swd <<EOF
$jpt
EOF
sname=$V_NAME
[ -n "$sname" ] || sname="$dkdz"
submit_point "$sjd" "$swd" "$sname" "$shiftid"
