# Pure geometry helpers. All coordinates are (longitude east, latitude north) in degrees.
# The spherical model and constants match csu_dk's app/buildings.py.
# jq is used instead of awk for libm functions because BusyBox awk often omits them.

geo_shift(){ # lon lat east_m north_m -> "lon lat"
 jq -ner --argjson lon "$1" --argjson lat "$2" --argjson east "$3" --argjson north "$4" '
  def R: 6371000; def D: 3.141592653589793/180;
  [($lon + $east/(R*D*($lat*D|cos))), ($lat + $north/(R*D))] | @tsv'
}

geo_probe(){ # lon lat radius_m bearing_deg -> "lon lat"
 jq -ner --argjson lon "$1" --argjson lat "$2" --argjson radius "$3" --argjson bearing "$4" '
  def R: 6371000; def D: 3.141592653589793/180;
  ($bearing*D) as $a |
  ($radius*($a|sin)) as $x | ($radius*($a|cos)) as $y |
  [($lon + $x/(R*D*($lat*D|cos))), ($lat + $y/(R*D))] | @tsv'
}

geo_distance(){ # lon1 lat1 lon2 lat2 -> metres
 jq -ner --argjson a1 "$1" --argjson b1 "$2" --argjson a2 "$3" --argjson b2 "$4" '
  def R: 6371000; def D: 3.141592653589793/180;
  (($b1*D)) as $la | (($b2*D)) as $lb |
  (((($lb-$la)/2)|sin) as $s1 | $s1*$s1) as $t1 |
  (((($a2-$a1)*D/2)|sin) as $s2 | $s2*$s2) as $t2 |
  ($t1 + ($la|cos)*($lb|cos)*$t2) as $h0 |
  (if $h0>1 then 1 else $h0 end) as $h |
  (2*R*atan2($h|sqrt; (1-$h)|sqrt))' 
}

geo_scatter(){ # lon lat radius_m u_hex v_hex -> "lon lat"
 jq -ner --argjson lon "$1" --argjson lat "$2" --argjson radius "$3" --arg uhex "$4" --arg vhex "$5" '
  def R: 6371000; def D: 3.141592653589793/180;
  def hv: explode | reduce .[] as $c (0;
   (if $c>=48 and $c<=57 then $c-48 elif $c>=97 and $c<=102 then $c-87
    elif $c>=65 and $c<=70 then $c-55 else 0 end) as $v | .*16 + $v);
  if $radius<=0 then [$lon,$lat] | @tsv
  else
   (($uhex|hv)/4294967296) as $u0 | (($vhex|hv)/4294967296) as $v0 |
   (if $u0<0 then 0 elif $u0>=1 then 0.9999999999 else $u0 end) as $u |
   (if $v0<0 then 0 elif $v0>=1 then 0.9999999999 else $v0 end) as $v |
   ($radius*($u|sqrt)) as $dist | (2*3.141592653589793*$v) as $bearing |
   ($dist*($bearing|sin)) as $east | ($dist*($bearing|cos)) as $north |
   [($lon + $east/(R*D*($lat*D|cos))), ($lat + $north/(R*D))] | @tsv
  end'
}

geo_solve(){ # lon1 lat1 lon2 lat2 lon3 lat3 d1 d2 d3 -> "lon lat"
 jq -ner --argjson x1 "$1" --argjson y1 "$2" --argjson x2 "$3" --argjson y2 "$4" \
     --argjson x3 "$5" --argjson y3 "$6" --argjson d1 "$7" --argjson d2 "$8" --argjson d3 "$9" '
  def R: 6371000; def D: 3.141592653589793/180;
  def ecef($lo;$la):
   ($la*D) as $p | ($lo*D) as $l |
   [R*($p|cos)*($l|cos), R*($p|cos)*($l|sin), R*($p|sin)];
  def dot($a;$b): ($a[0]*$b[0])+($a[1]*$b[1])+($a[2]*$b[2]);
  def cross($a;$b): [($a[1]*$b[2]-$a[2]*$b[1]), ($a[2]*$b[0]-$a[0]*$b[2]), ($a[0]*$b[1]-$a[1]*$b[0])];
  def geo($v): [atan2($v[1]; $v[0])/D, atan2($v[2]; ($v[0]*$v[0]+$v[1]*$v[1])|sqrt)/D];
  def hav($lo1;$la1;$lo2;$la2):
   (($la1*D)) as $a | (($la2*D)) as $b |
   (((($b-$a)/2)|sin) as $s1 | $s1*$s1) as $t1 |
   (((($lo2-$lo1)*D/2)|sin) as $s2 | $s2*$s2) as $t2 |
   ($t1 + ($a|cos)*($b|cos)*$t2) as $h0 |
   (if $h0>1 then 1 else $h0 end) as $h |
   (2*R*atan2($h|sqrt; (1-$h)|sqrt));
  ([ecef($x1;$y1), ecef($x2;$y2), ecef($x3;$y3)]) as $p |
  ([$d1,$d2,$d3] | map(2*R*(./(2*R)|sin))) as $ch |
  (($p[1]) as $q1 | [range(0;3) as $k | 2*($q1[$k]-$p[0][$k])]) as $n1 |
  (($p[2]) as $q2 | [range(0;3) as $k | 2*($q2[$k]-$p[0][$k])]) as $n2 |
  (($p[1]|map(.*.)) as $sq1 | (($p[0]|map(.*.)) as $sq0 | (($sq1|add)-($sq0|add)+$ch[0]*$ch[0]-$ch[1]*$ch[1]))) as $k1 |
  (($p[2]|map(.*.)) as $sq2 | (($p[0]|map(.*.)) as $sq0 | (($sq2|add)-($sq0|add)+$ch[0]*$ch[0]-$ch[2]*$ch[2]))) as $k2 |
  (dot($n1;$n2)) as $n1n2 | (dot($n1;$n1)) as $a11 | (dot($n2;$n2)) as $a22 |
  ($a11*$a22-$n1n2*$n1n2) as $det |
  if $det <= 1e-6*$a11*$a22 then "三个探点重合了，无法测定坐标" | halt_error(2)
  else
   cross($n1;$n2) as $along |
   (($k1*$a22-$k2*$n1n2)/$det) as $ca | (($k2*$a11-$k1*$n1n2)/$det) as $cb |
   ([range(0;3) as $k | $ca*$n1[$k]+$cb*$n2[$k]]) as $anchor |
   (dot($along;$along)) as $qa | (2*dot($anchor;$along)) as $qb | (dot($anchor;$anchor)-R*R) as $qc |
   ($qb*$qb-4*$qa*$qc) as $disc |
   (if $disc<=0 then [-$qb/(2*$qa)] else ($disc|sqrt) as $sr | [(-$qb+$sr)/(2*$qa), (-$qb-$sr)/(2*$qa)] end) as $roots |
   ([ $roots[] as $t |
     ([range(0;3) as $k | $anchor[$k]+$t*$along[$k]] | geo(.)) as $cand |
     ([hav($cand[0];$cand[1];$x1;$y1)-$d1, hav($cand[0];$cand[1];$x2;$y2)-$d2, hav($cand[0];$cand[1];$x3;$y3)-$d3] | map(if .<0 then -. else . end) | max) as $err |
     {c:$cand, e:$err} ] | min_by(.e) | .c) as $best |
   $best | @tsv
  end'
}
