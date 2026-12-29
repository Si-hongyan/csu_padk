check(){
 rc=0
 rm -f "$ram/update"
 msg=$(sh "$root/dk.sh" "$1" "$ram" "$day" < "$2" 2>/dev/null) || rc=$?
}
renew(){
 reason='单点登录连接失败，请检查网络'
 jq -er '.jar//"# Netscape HTTP Cookie File"' account >jar || return 1
 url='https://ca.csu.edu.cn/authserver/login?service=https%3A%2F%2Fzhxg.csu.edu.cn%2Ffdcwonsun%2Fcaslogin_h5.jsp'
 dest=$(curl -q -fsL --proto '=https' --max-redirs 4 --max-time 25 --noproxy '*' -b jar -c jar2 -o page -w '%{url_effective}' "$url") || return 1
 case "$dest" in https://zhxg.csu.edu.cn/fdcwonsun/caslogin_h5.jsp*) ;; *) password_login || return 1;; esac
 reason='更新业务会话失败，请手动同步' 
 casual=$(openssl rand -hex 8) || return 1
 key=$(printf '%.8s' "$casual" | awk 'BEGIN{s="0123456789abcdef"}{for(i=1;i<=8;i++){x=index(s,substr($0,i,1))-1;printf "%02x",x+(x<10?48:87)}}')
 jq -Rsc --arg c "$casual" '
 def field($n): ([capture("var\\s+"+$n+"\\s*=\\s*[\u0027\u0022](?<v>[^\u0027\u0022]*)").v][0]//""|@uri|@uri);
 {tyrzpt:"1",channeld:"1",yhzh:field("uid"),lzc:field("lzc"),caasual:$c}|select(.yhzh!="")' page >input || return 1
 [ -s input ] || return 1
 curl -q -fs --max-time 20 --noproxy '*' -H 'Content-Type: application/json; charset=utf-8' -H 'deviceType: 4' --data-binary @input https://zhxg.csu.edu.cn/znzhxgpt/basesys/rbac-yh/login-other |
 jq -ecs --arg k "$key" --slurpfile a account --rawfile j jar2 '
 .[0].data.token|strings|select(length>0) as $t|
 $a[0]+{token:$t,key:$k,jar:($j|split("\n")|map(select(test("^(#HttpOnly_)?ca[.]csu[.]edu[.]cn\\t")))|join("\n"))}' >new || return 1
 [ -s new ] || return 1
 check status new
 case $rc in
  0|5)
   apply_update new || return 1
   rm -f "$ram/update"
   commit new || return 1;;
  *)
   rm -f "$ram/update"
   return 1;;
 esac
}
# Only a verified CAS login form and an explicit false permit one submission.
password_login(){
 reason='登录页异常，请手动验证'
 case "$dest" in https://ca.csu.edu.cn/authserver/login*) ;; *) return 1;; esac
 jq -Rsce '
 def field($id): [match("<input[^>]*>";"ig").string|select(test("id=[\u0022\u0027]"+$id+"[\u0022\u0027]"))|
 capture("value=[\u0022\u0027](?<s>[^\u0022\u0027]+)").s][0];
 {execution:field("execution"),salt:field("pwdEncryptSalt")}|select(.execution and .salt)' page >fields || return 1
 jq -erj '.user|strings|select(test("^[0-9]+$"))' account >student || return 1
 reason='验证码状态未知，已停止，请人工确认'
 curl -q -fsS --noproxy '*' --max-time 20 -b jar2 -c jar3 -G --data-urlencode username@student \
  "https://ca.csu.edu.cn/authserver/checkNeedCaptcha.htl?_=$(date +%s)000" -o need || return 1
 case "$(jq -rs 'if length==1 and (.[0].isNeed|type)=="boolean" then .[0].isNeed else "unknown" end' need)" in
  false) ;;
  true) halt=1; reason='需要验证码，请在学校页面验证后重新同步'; return 1;;
  *) return 1;;
 esac
 reason='登录参数异常，已停止'
 salt=$(jq -er '.salt|select(test("^[a-zA-Z0-9]{16}$|^[a-zA-Z0-9]{24}$|^[a-zA-Z0-9]{32}$"))' fields) || return 1
 jq -erj '.execution' fields >execution || return 1
 hexkey=$(printf %s "$salt" | openssl base64 -A | awk 'BEGIN{s="ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"}
 {n=v=0;for(i=1;i<=length;i++){x=index(s,substr($0,i,1))-1;if(x<0)break;v=v*64+x;n+=6;if(n>=8){n-=8;p=(n==4?16:n==2?4:1);printf "%02x",int(v/p);v=v%p}}}')
 bits=$(printf %s "$salt" | awk '{print 8*length}')
 iv=$(openssl rand -hex 16) || return 1
 prefix=$(openssl rand -hex 32) || return 1
 jq -ejr --arg p "$prefix" '.password|strings|select(length>0)|$p+.' account |
  openssl enc "-aes-$bits-cbc" -K "$hexkey" -iv "$iv" -a -A >credential || return 1
 [ "$(wc -c <credential)" -gt 88 ] || return 1
 halt=1; reason='登录未确认，请手动检查账号、密码或验证码'
 dest=$(curl -q -fsS --noproxy '*' --max-time 25 -b jar3 -c jar2 -o result -w '%{redirect_url}' \
  --data-urlencode username@student --data-urlencode password@credential --data-urlencode execution@execution \
  --data 'captcha=&_eventId=submit&cllt=userNameLogin&dllt=generalLogin&lt=&rememberMe=true' "$url") || return 1
 case "$dest" in
  https://zhxg.csu.edu.cn/fdcwonsun/caslogin_h5.jsp\?*) ;;
  *) if grep -q '验证码' result; then halt=1; reason='需要验证码，请手动验证并同步'; fi; return 1;;
 esac
 halt=0; reason='已登录，业务会话更新失败，请重新同步'
 curl -q -fsS --noproxy '*' --max-time 20 -b jar2 -o page "$dest" || return 1
}
