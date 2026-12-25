#!/usr/bin/env bash
#
# End-to-end tests for the hive-go CLI against a real HiveServer2.
#
# Required environment:
#   HIVE_HOST=127.0.0.1
#   HIVE_PORT=10000
#   HIVE_AUTH=none|nosasl|ldap
#   HIVE_USER=hive
#   HIVE_ALLOW_DDL=1
#
# Optional:
#   HIVE_PASSWORD=...      (never written to artifacts)
#   HIVE_CONF_DIR=...      (otherwise the client defaults are used)
#   E2E_SLOW=1             (run the cancellation case)
#   UPDATE_GOLDEN=1        (rewrite golden files from this run)
#   HIVE_BIN=...           (use a prebuilt binary)

set -uo pipefail

E2E_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$E2E_DIR/../../.." && pwd)
BIN=${HIVE_BIN:-${HIVE_GO_BIN:-$ROOT/hive-go}}
GOLDEN="$E2E_DIR/golden"

HOST=${HIVE_HOST:-127.0.0.1}
PORT=${HIVE_PORT:-10000}
AUTH=${HIVE_AUTH:-none}
USER=${HIVE_USER:-hive}
ALLOW_DDL=${HIVE_ALLOW_DDL:-0}
SLOW=${E2E_SLOW:-0}

if [ "$ALLOW_DDL" != "1" ]; then
  echo "HIVE_ALLOW_DDL=1 is required: this test creates and drops a temporary database." >&2
  exit 2
fi

if [ -n "${HIVE_PASSWORD:-}" ]; then
  export HIVE_PASSWORD
fi

if [ ! -x "$BIN" ]; then
  echo "building hive-go..." >&2
  (cd "$ROOT" && GOTOOLCHAIN=local CGO_ENABLED=0 go build -trimpath -o hive-go ./cmd/hive-go) || exit 1
fi

TS=$(date -u +%Y-%m-%dT%H-%M-%SZ)
ARTIFACTS="$E2E_DIR/artifacts/${TS}_$$"
mkdir -p "$ARTIFACTS/cases" "$ARTIFACTS/sql" "$GOLDEN"
COMMANDS_LOG="$ARTIFACTS/commands.log"
: > "$COMMANDS_LOG"

DB="hive_go_e2e_$(date -u +%Y%m%d%H%M%S)_$$"
LOC="/tmp/$DB"
SETUP_OK=0
CLEANED=0

PASS=0
FAIL=0
SKIP=0
: > "$ARTIFACTS/report.tsv"

hive_cmd() {
  "$BIN" --no-hiverc -u "hive2://$HOST:$PORT/default" -n "$USER" --auth "$AUTH" "$@"
}

log_cmd() {
  printf '%s\n' "$*" >> "$COMMANDS_LOG"
}

record() {
  local name=$1 status=$2 code=$3
  printf '%s\t%s\t%s\n' "$name" "$status" "$code" >> "$ARTIFACTS/report.tsv"
  case "$status" in
    PASS) PASS=$((PASS + 1)) ;;
    FAIL) FAIL=$((FAIL + 1)) ;;
    SKIP) SKIP=$((SKIP + 1)) ;;
  esac
  printf '%-5s %-24s exit=%s\n' "$status" "$name" "$code" | tee -a "$ARTIFACTS/report.txt"
}

cleanup() {
  [ "$CLEANED" = 1 ] && return
  CLEANED=1
  trap - EXIT INT TERM
  if [ "$SETUP_OK" = 1 ]; then
    hive_cmd -e "DROP DATABASE IF EXISTS \`$DB\` CASCADE" \
      >"$ARTIFACTS/cleanup.stdout" 2>"$ARTIFACTS/cleanup.stderr" || true
    local left
    left=$(hive_cmd --output-format csv --no-header -e "SHOW DATABASES LIKE '$DB'" 2>>"$ARTIFACTS/cleanup.stderr" | wc -l)
    printf 'cleanup: remaining_databases=%s\n' "$left" >> "$ARTIFACTS/cleanup.stdout"
    if command -v hdfs >/dev/null 2>&1 && hdfs ls "$LOC" >/dev/null 2>&1; then
      hdfs rm -r "$LOC" >>"$ARTIFACTS/cleanup.stdout" 2>>"$ARTIFACTS/cleanup.stderr" || true
    fi
  fi
  {
    printf 'summary: PASS=%d FAIL=%d SKIP=%d\n' "$PASS" "$FAIL" "$SKIP"
    printf 'artifacts: %s\n' "$ARTIFACTS"
    printf 'database: %s\n' "$DB"
  } >> "$ARTIFACTS/report.txt"

  # report.json (names and statuses are controlled, so simple escaping is fine)
  {
    printf '{\n  "timestamp": "%s",\n  "host": "%s",\n  "port": %s,\n' "$TS" "$HOST" "$PORT"
    printf '  "auth": "%s",\n  "user": "%s",\n  "database": "%s",\n' "$AUTH" "$USER" "$DB"
    printf '  "pass": %d,\n  "fail": %d,\n  "skip": %d,\n' "$PASS" "$FAIL" "$SKIP"
    printf '  "cases": [\n'
    local first=1 name status code
    while IFS=$'\t' read -r name status code; do
      [ -z "${name:-}" ] && continue
      [ "$first" = 1 ] || printf ',\n'
      first=0
      printf '    {"name": "%s", "status": "%s", "exit": %s}' "$name" "$status" "${code:-0}"
    done < "$ARTIFACTS/report.tsv"
    printf '\n  ]\n}\n'
  } > "$ARTIFACTS/report.json"

  if [ "$FAIL" -ne 0 ]; then
    exit 1
  fi
  exit 0
}
trap cleanup EXIT INT TERM

# ---------------------------------------------------------------- setup

log_cmd "CREATE DATABASE \`$DB\` LOCATION '$LOC'"
if ! hive_cmd -e "CREATE DATABASE \`$DB\` LOCATION '$LOC'" >"$ARTIFACTS/setup.stdout" 2>"$ARTIFACTS/setup.stderr"; then
  echo "failed to create test database $DB" >&2
  cat "$ARTIFACTS/setup.stderr" >&2
  SETUP_OK=0
  FAIL=$((FAIL + 1))
  printf 'FAIL\tsetup\t1\n' >> "$ARTIFACTS/report.tsv"
  printf 'FAIL  setup\n' | tee -a "$ARTIFACTS/report.txt"
  exit 1
fi
SETUP_OK=1

log_cmd "CREATE TABLE e2e_types (id INT, s STRING, d DOUBLE) STORED AS ORC"
if ! hive_cmd -d "$DB" -e "CREATE TABLE e2e_types (id INT, s STRING, d DOUBLE) STORED AS ORC" \
  >>"$ARTIFACTS/setup.stdout" 2>>"$ARTIFACTS/setup.stderr"; then
  echo "failed to create e2e_types" >&2
  exit 1
fi

cat > "$ARTIFACTS/sql/types_insert.sql" <<'SQL'
INSERT INTO e2e_types VALUES
(0,NULL,0.0),
(1,'v1',1.1),
(2,'v2',2.2),
(3,'v3',3.3),
(4,'v4',4.4),
(5,'v5',5.5),
(6,'v6',6.6),
(7,NULL,7.7),
(8,NULL,8.8),
(9,NULL,9.9),
(10,'v10',10.1),
(11,'v11',11.11),
(12,'v12',12.12),
(13,'v13',13.13),
(14,'v14',14.14),
(15,NULL,15.15),
(16,NULL,16.16),
(17,'中文😀',17.17),
(18,'line1\nline2',18.18),
(19,'tab\there',19.19),
(20,"quote's",20.20),
(21,'back\\slash',21.21);
SQL

log_cmd "LOAD types_insert.sql"
if ! hive_cmd -d "$DB" -f "$ARTIFACTS/sql/types_insert.sql" \
  >>"$ARTIFACTS/setup.stdout" 2>>"$ARTIFACTS/setup.stderr"; then
  echo "failed to insert e2e_types rows" >&2
  exit 1
fi

# Server version for env.txt; not part of the pass/fail cases.
hive_cmd --output-format csv --no-header -e "SELECT version()" >"$ARTIFACTS/server_version.txt" 2>>"$ARTIFACTS/setup.stderr" || true
{
  printf 'timestamp=%s\n' "$TS"
  printf 'host=%s\nport=%s\nauth=%s\nuser=%s\n' "$HOST" "$PORT" "$AUTH" "$USER"
  printf 'hive=%s\n' "$("$BIN" --version)"
  printf 'go=%s\n' "$(go version 2>/dev/null || echo unknown)"
  printf 'server=%s\n' "$(tr -d '\n' < "$ARTIFACTS/server_version.txt" 2>/dev/null || true)"
  printf 'database=%s\n' "$DB"
} > "$ARTIFACTS/env.txt"

# ---------------------------------------------------------------- helpers

run_case() {
  local name=$1 expected=$2 snippet=$3
  local dir="$ARTIFACTS/cases/$name"
  mkdir -p "$dir"
  printf '%s\n' "$snippet" > "$dir/cmd"
  log_cmd "$snippet"
  ( eval "$snippet" ) >"$dir/stdout" 2>"$dir/stderr"
  local code=$?
  printf '%s\n' "$code" > "$dir/exit"
  if [ "$code" -ne "$expected" ]; then
    printf 'expected exit %s, got %s\n' "$expected" "$code" >> "$dir/failure"
    record "$name" FAIL "$code"
    return 1
  fi
  return 0
}

golden_check() {
  local name=$1
  local dir="$ARTIFACTS/cases/$name"
  sed -e "s|$DB|hive_go_e2e|g" "$dir/stdout" > "$dir/stdout.normalized"
  if [ "${UPDATE_GOLDEN:-0}" = "1" ]; then
    cp "$dir/stdout.normalized" "$GOLDEN/$name.txt"
    record "$name" PASS 0
    return 0
  fi
  if diff -u "$GOLDEN/$name.txt" "$dir/stdout.normalized" > "$dir/diff"; then
    record "$name" PASS 0
    return 0
  fi
  record "$name" FAIL 0
  return 1
}

run_golden() {
  local name=$1 snippet=$2
  if run_case "$name" 0 "$snippet"; then
    golden_check "$name"
  fi
}

# ---------------------------------------------------------------- cases

run_golden basic_table \
  "hive_cmd -e \"SELECT 1 AS x, 'a' AS s, true AS b, NULL AS n\""
run_golden basic_vertical \
  "hive_cmd --output-format vertical -e \"SELECT 1 AS x, 'a' AS s, true AS b, NULL AS n\""
run_golden basic_markdown \
  "hive_cmd --output-format markdown -e \"SELECT 1 AS x, 'a' AS s, true AS b, NULL AS n\""
run_golden basic_csv \
  "hive_cmd --output-format csv -e \"SELECT 1 AS x, 'a' AS s, true AS b, NULL AS n\""
run_golden basic_tsv \
  "hive_cmd --output-format tsv -e \"SELECT 1 AS x, 'a' AS s, true AS b, NULL AS n\""
run_golden basic_json \
  "hive_cmd --output-format json -e \"SELECT 1 AS x, 'a' AS s, true AS b, NULL AS n\""
run_golden jsonl_output \
  "hive_cmd --output-format jsonl -e \"SELECT 1 AS id, '中文' AS s, CAST(NULL AS STRING) AS n, unhex('4142') AS b\""
run_golden wide_chars \
  "hive_cmd -e \"SELECT 17 AS id, '中文😀' AS s, 3.14 AS d\""
run_golden max_column_width \
  "hive_cmd --max-column-width 8 -e \"SELECT '中文字符串abc' AS s, 123456789 AS n\""
run_golden null_empty \
  "hive_cmd --null-empty -e \"SELECT CAST(NULL AS STRING) AS n\""
run_golden binary_hex \
  "hive_cmd --binary-format hex -e \"SELECT unhex('4142') AS b\""
run_golden binary_text \
  "hive_cmd --binary-format text -e \"SELECT unhex('4142') AS b\""

TYPE_QUERY="SELECT CAST(1 AS TINYINT) AS ti, CAST(2 AS SMALLINT) AS si, CAST(3 AS INT) AS i, CAST(4 AS BIGINT) AS bi, CAST(5.5 AS FLOAT) AS f, CAST(6.25 AS DOUBLE) AS d, CAST(7.125 AS DECIMAL(10,3)) AS decv, CAST('2024-01-02' AS DATE) AS dt, CAST('2024-01-02 03:04:05' AS TIMESTAMP) AS ts, CAST('abc' AS CHAR(5)) AS ch, CAST('abcdef' AS VARCHAR(4)) AS vc, array('a','b') AS arr, map('k', 1) AS m, named_struct('x', 1, 'y', 'z') AS st, CAST('bin' AS BINARY) AS binv"
run_golden types_table "hive_cmd -e \"$TYPE_QUERY\""
run_golden types_json "hive_cmd --output-format json -e \"$TYPE_QUERY\""

cat > "$ARTIFACTS/sql/multi.sql" <<'SQL'
-- leading line comment; this semicolon must not split
SELECT 1 AS a;
/* block comment ; with a semicolon */
SELECT ';' AS semi;
SELECT 2 AS b
SQL
run_golden multi_script "hive_cmd -f '$ARTIFACTS/sql/multi.sql'"

cat > "$ARTIFACTS/sql/vars.sql" <<'SQL'
SELECT '${hivevar:name}' AS v, '${hiveconf:custom.flag}' AS c;
SELECT '\${hivevar:name}' AS escaped;
SET custom.flag;
SQL
run_golden vars_hiveconf \
  "hive_cmd --hivevar name=world --hiveconf custom.flag=a,b -f '$ARTIFACTS/sql/vars.sql'"

cat > "$ARTIFACTS/sql/vars_undefined.sql" <<'SQL'
SELECT '${hivevar:missing}' AS v;
SQL
if run_case vars_undefined 2 "hive_cmd -f '$ARTIFACTS/sql/vars_undefined.sql'"; then
  if grep -q 'undefined variable' "$ARTIFACTS/cases/vars_undefined/stderr"; then
    record vars_undefined PASS 2
  else
    record vars_undefined FAIL 2
  fi
fi

cat > "$ARTIFACTS/sql/delimiter.sql" <<'SQL'
SELECT 'a;;b' AS s;;
SELECT 2 AS n;;
SQL
run_golden delimiter_string "hive_cmd --delimiter ';;' -f '$ARTIFACTS/sql/delimiter.sql'"

run_golden ddl_types \
  "hive_cmd -d '$DB' --fetch-size 7 -e 'SELECT id, s, d FROM e2e_types ORDER BY id'"

run_case meta_commands 0 \
  "printf '!set outputformat csv\n!tables\n!columns e2e_types\n!quit\n' | hive_cmd -d '$DB'"
if [ -f "$ARTIFACTS/cases/meta_commands/exit" ] && [ "$(cat "$ARTIFACTS/cases/meta_commands/exit")" = 0 ]; then
  golden_check meta_commands
fi

printf 'select 1;\n' > "$ARTIFACTS/history"
echo "SELECT 300 AS run_value;" > "$ARTIFACTS/sql/run.sql"
cat > "$ARTIFACTS/sql/meta_new.in" <<EOF
!dbinfo
!describe e2e_types
!source $ARTIFACTS/sql/run.sql
!outputformat jsonl
SELECT 1 AS x;
!record $ARTIFACTS/record.txt
SELECT 2 AS r;
!record off
!history
!quit
EOF
run_case meta_new 0 \
  "cat '$ARTIFACTS/sql/meta_new.in' | hive_cmd -d '$DB' --history-file '$ARTIFACTS/history'"
if [ "$(cat "$ARTIFACTS/cases/meta_new/exit" 2>/dev/null)" = 0 ]; then
  mdir="$ARTIFACTS/cases/meta_new"
  if grep -q 'version = ' "$mdir/stderr" &&
     grep -q 'protocol = V' "$mdir/stderr" &&
     grep -q 'select 1;' "$mdir/stderr" &&
     grep -q 'run_value' "$mdir/stdout" &&
     grep -q '^| id' "$mdir/stdout" &&
     grep -q '{"x": 1}' "$mdir/stdout" &&
     grep -q '{"r": 2}' "$mdir/stdout" &&
     grep -q '{"r": 2}' "$ARTIFACTS/record.txt" &&
     ! grep -q '{"x": 1}' "$ARTIFACTS/record.txt"; then
    record meta_new PASS 0
  else
    record meta_new FAIL 0
  fi
fi

# 5000 rows at fetch-size 7; the array is generated locally.
run_case paging 0 \
  "hive_cmd --fetch-size 7 --output-format csv --no-header -e \"SELECT explode(array(\$(seq -s, 0 4999))) AS n\""
if [ -f "$ARTIFACTS/cases/paging/exit" ] && [ "$(cat "$ARTIFACTS/cases/paging/exit")" = 0 ]; then
  pdir="$ARTIFACTS/cases/paging"
  lines=$(wc -l < "$pdir/stdout")
  first=$(head -1 "$pdir/stdout")
  last=$(tail -1 "$pdir/stdout")
  sum=$(awk '{s+=$1} END {printf "%.0f", s}' "$pdir/stdout")
  if [ "$lines" = 5000 ] && [ "$first" = 0 ] && [ "$last" = 4999 ] && [ "$sum" = 12497500 ]; then
    record paging PASS 0
  else
    printf 'paging mismatch: lines=%s first=%s last=%s sum=%s\n' "$lines" "$first" "$last" "$sum" >> "$pdir/failure"
    record paging FAIL 0
  fi
fi

# Streaming tables cannot know the final widths up front. With 1100 rows the
# 4-digit values appear after the first block, so the client must widen the
# column instead of truncating values.
run_case stream_reblock 0 \
  "hive_cmd --stream --fetch-size 7 -e \"SELECT explode(array(\$(seq -s, 0 1099))) AS n\""
if [ "$(cat "$ARTIFACTS/cases/stream_reblock/exit" 2>/dev/null)" = 0 ]; then
  sdir="$ARTIFACTS/cases/stream_reblock"
  rows=$(grep -c '^|' "$sdir/stdout")
  headers=$(grep -c '^| n' "$sdir/stdout")
  data=$((rows - headers))
  last=$(grep '^|' "$sdir/stdout" | grep -v '^| n' | tail -1 | tr -d ' |')
  if [ "$data" = 1100 ] && [ "$last" = 1099 ] && ! grep -q '…' "$sdir/stdout"; then
    record stream_reblock PASS 0
  else
    printf 'stream mismatch: data=%s last=%s headers=%s\n' "$data" "$last" "$headers" >> "$sdir/failure"
    record stream_reblock FAIL 0
  fi
fi

run_case error_table 1 "hive_cmd -e 'SELECT * FROM no_such_table_e2e'"
if [ "$(cat "$ARTIFACTS/cases/error_table/exit" 2>/dev/null)" = 1 ]; then
  if grep -q 'Table not found' "$ARTIFACTS/cases/error_table/stderr" &&
     grep -q 'sqlState=42S02' "$ARTIFACTS/cases/error_table/stderr"; then
    record error_table PASS 1
  else
    record error_table FAIL 1
  fi
fi

run_case error_flag 2 "'$BIN' --no-such-flag"
if [ "$(cat "$ARTIFACTS/cases/error_flag/exit" 2>/dev/null)" = 2 ] &&
   grep -q 'unknown option' "$ARTIFACTS/cases/error_flag/stderr"; then
  record error_flag PASS 2
else
  record error_flag FAIL 2
fi

cat > "$ARTIFACTS/sql/init.sql" <<'SQL'
SELECT 100 AS init_value;;
SQL
cat > "$ARTIFACTS/sql/force.sql" <<'SQL'
SELECT * FROM no_such_table_e2e;; SELECT 200 AS good_value;;
SQL
run_case init_force_delimiter 1 \
  "hive_cmd -i '$ARTIFACTS/sql/init.sql' --delimiter ';;' --force -f '$ARTIFACTS/sql/force.sql'"
if [ "$(cat "$ARTIFACTS/cases/init_force_delimiter/exit" 2>/dev/null)" = 1 ]; then
  idir="$ARTIFACTS/cases/init_force_delimiter"
  if grep -q 'init_value' "$idir/stdout" &&
     grep -q 'good_value' "$idir/stdout" &&
     grep -q 'Table not found' "$idir/stderr"; then
    record init_force_delimiter PASS 1
  else
    record init_force_delimiter FAIL 1
  fi
fi

url_error_case() {
  local name=$1 url=$2 want=$3
  if run_case "$name" 2 "'$BIN' --no-hiverc -u '$url' -n '$USER' --auth '$AUTH' -e 'SELECT 1'"; then
    if grep -q "$want" "$ARTIFACTS/cases/$name/stderr"; then
      record "$name" PASS 2
    else
      record "$name" FAIL 2
    fi
  fi
}

url_error_case url_zk \
  "jdbc:hive2://$HOST:$PORT/default;serviceDiscoveryMode=zooKeeper;zooKeeperNamespace=hiveserver2" \
  "ZooKeeper service discovery"
url_error_case url_ssl_invalid "hive2://$HOST:$PORT/default;ssl=maybe" "URL ssl"
url_error_case url_http_invalid "hive2://$HOST:$PORT/default;transportMode=bogus" "unsupported transport mode"
url_error_case url_principal "hive2://$HOST:$PORT/default;principal=hive/_HOST@EXAMPLE.COM" "Kerberos"
url_error_case url_multihost_invalid "hive2://$HOST:notaport,$HOST:$PORT/default" "invalid port"
url_error_case url_sasl_qop "hive2://$HOST:$PORT/default;saslQop=auth-int" "SASL QOP"

# Basic multi-host failover: port 1 fails fast, client falls back to the second host.
if run_case multihost_failover 0 \
  "'$BIN' --no-hiverc -u 'hive2://127.0.0.1:1,$HOST:$PORT/default' -n '$USER' --auth '$AUTH' --connect-timeout 3s --output-format csv --no-header -e 'SELECT 1 AS failover_ok'"; then
  if [ "$(cat "$ARTIFACTS/cases/multihost_failover/stdout")" = "1" ]; then
    record multihost_failover PASS 0
  else
    record multihost_failover FAIL 0
  fi
fi

# Proxy user (--proxy-user and ;hive.server2.proxy.user=...).
cat > "$ARTIFACTS/sql/proxy_user.sql" <<'SQL'
SELECT '${hiveconf:hive.server2.proxy.user}' AS proxy_user;
SQL
if run_case proxy_user 0 \
  "hive_cmd --proxy-user '$USER' --output-format csv --no-header -f '$ARTIFACTS/sql/proxy_user.sql' && '$BIN' --no-hiverc -u 'hive2://$HOST:$PORT/default;hive.server2.proxy.user=$USER' -n '$USER' --auth '$AUTH' --output-format csv --no-header -f '$ARTIFACTS/sql/proxy_user.sql'"; then
  if [ "$(cat "$ARTIFACTS/cases/proxy_user/stdout")" = "$(printf '%s\n%s' "$USER" "$USER")" ]; then
    record proxy_user PASS 0
  else
    record proxy_user FAIL 0
  fi
fi

# TLS and HTTP transport options are valid configuration and must fail at the
# transport/connection layer (exit 1) against a plain binary server, not as
# usage errors (exit 2).
if run_case transport_ssl_connect 1 \
  "'$BIN' --no-hiverc -u 'hive2://$HOST:$PORT/default;ssl=true' -n '$USER' --auth '$AUTH' --connect-timeout 3s --socket-timeout 3s -e 'SELECT 1'"; then
  record transport_ssl_connect PASS 1
fi
if run_case transport_http_connect 1 \
  "'$BIN' --no-hiverc -u 'hive2://$HOST:$PORT/default;transportMode=http;httpPath=cliservice' -n '$USER' --auth '$AUTH' --connect-timeout 3s --socket-timeout 3s -e 'SELECT 1'"; then
  record transport_http_connect PASS 1
fi

# Dynamic SET synchronization with ${hivevar:...}, ${hiveconf:...}, and
# hive.variable.substitute toggle.
cat > "$ARTIFACTS/sql/dynamic_set.sql" <<'SQL'
SET hivevar:a = hello;
SET hivevar:b = ${hivevar:a}_world;
SELECT '${hivevar:b}' AS v;
SET hiveconf:dyn.prop = 42;
SELECT '${hiveconf:dyn.prop}' AS c;
SET hive.variable.substitute = false;
SELECT '${not_expanded}' AS lit;
SET hive.variable.substitute = true;
SELECT '${hivevar:a}' AS restored;
SQL
if run_case dynamic_set 0 \
  "hive_cmd -S --output-format csv --no-header -f '$ARTIFACTS/sql/dynamic_set.sql'"; then
  ddir="$ARTIFACTS/cases/dynamic_set"
  if [ "$(cat "$ddir/stdout")" = "$(printf 'hello_world\n42\n${not_expanded}\nhello')" ] &&
     [ ! -s "$ddir/stderr" ]; then
    record dynamic_set PASS 0
  else
    printf 'unexpected dynamic_set output\n' >> "$ddir/failure"
    record dynamic_set FAIL 0
  fi
fi

# Classic Hive CLI compatibility: repeatable -e, --define, -S, bare source,
# and bare quit; / exit;.
echo "SELECT '\${hivevar:tag}' AS src_tag;" > "$ARTIFACTS/sql/classic_src.sql"
if run_case classic_compat 0 \
  "hive_cmd -S --output-format csv --no-header --define tag=from_define -e 'SELECT 1 AS a' -e 'source $ARTIFACTS/sql/classic_src.sql; quit; SELECT 999 AS skipped;'"; then
  cdir="$ARTIFACTS/cases/classic_compat"
  if [ "$(cat "$cdir/stdout")" = "$(printf '1\nfrom_define')" ] &&
     ! grep -q '999' "$cdir/stdout"; then
    record classic_compat PASS 0
  else
    printf 'unexpected classic_compat output\n' >> "$cdir/failure"
    record classic_compat FAIL 0
  fi
fi

# quit/exit inside a sourced file must terminate the outer script too, for both
# bare `source` and `!source`. Also verifies trailing comments on quit.
cat > "$ARTIFACTS/sql/src_quit.sql" <<'SQL'
SELECT 111 AS before_quit;
quit -- stop outer script too
;
SELECT 222 AS after_quit;
SQL
if run_case source_quit 0 \
  "hive_cmd -S --output-format csv --no-header -e 'source $ARTIFACTS/sql/src_quit.sql; SELECT 999 AS outer_should_not_run;'"; then
  sqdir="$ARTIFACTS/cases/source_quit"
  if [ "$(cat "$sqdir/stdout")" = "111" ] && [ ! -s "$sqdir/stderr" ]; then
    record source_quit PASS 0
  else
    printf 'unexpected source_quit output\n' >> "$sqdir/failure"
    record source_quit FAIL 0
  fi
fi
if run_case meta_source_quit 0 \
  "printf '!source %s\nSELECT 999 AS outer_should_not_run;\n' '$ARTIFACTS/sql/src_quit.sql' | hive_cmd -S --output-format csv --no-header"; then
  msqdir="$ARTIFACTS/cases/meta_source_quit"
  if [ "$(cat "$msqdir/stdout")" = "111" ] && [ ! -s "$msqdir/stderr" ]; then
    record meta_source_quit PASS 0
  else
    printf 'unexpected meta_source_quit output\n' >> "$msqdir/failure"
    record meta_source_quit FAIL 0
  fi
fi

# Automatic .hiverc loading ($HIVE_CONF_DIR/.hiverc and ~/.hiverc), --no-hiverc,
# silent init execution, and repeatable -i init files.
mkdir -p "$ARTIFACTS/rc-conf" "$ARTIFACTS/rc-home"
printf 'SET hivevar:gvar=global_rc;\n' > "$ARTIFACTS/rc-conf/.hiverc"
printf 'SET hivevar:uvar=user_rc;\n' > "$ARTIFACTS/rc-home/.hiverc"
cat > "$ARTIFACTS/sql/hiverc_auto.sql" <<'SQL'
SELECT '${hivevar:gvar}', '${hivevar:uvar}';
SQL
cat > "$ARTIFACTS/sql/hiverc_disabled.sql" <<'SQL'
SELECT '${hivevar:uvar}';
SQL
cat > "$ARTIFACTS/sql/init_repeatable.sql" <<'SQL'
SELECT '${hivevar:i1}', '${hivevar:i2}';
SQL
if run_case hiverc_auto 0 \
  "HOME='$ARTIFACTS/rc-home' HIVE_CONF_DIR='$ARTIFACTS/rc-conf' '$BIN' -u 'hive2://$HOST:$PORT/default' -n '$USER' --auth '$AUTH' --output-format csv --no-header -f '$ARTIFACTS/sql/hiverc_auto.sql'"; then
  hdir="$ARTIFACTS/cases/hiverc_auto"
  if [ "$(cat "$hdir/stdout")" = "global_rc,user_rc" ] && [ ! -s "$hdir/stderr" ]; then
    record hiverc_auto PASS 0
  else
    printf 'unexpected hiverc_auto stdout/stderr\n' >> "$hdir/failure"
    record hiverc_auto FAIL 0
  fi
fi
if run_case hiverc_disabled 2 \
  "HOME='$ARTIFACTS/rc-home' HIVE_CONF_DIR='$ARTIFACTS/rc-conf' '$BIN' --no-hiverc -u 'hive2://$HOST:$PORT/default' -n '$USER' --auth '$AUTH' -f '$ARTIFACTS/sql/hiverc_disabled.sql'"; then
  if grep -q 'undefined variable' "$ARTIFACTS/cases/hiverc_disabled/stderr"; then
    record hiverc_disabled PASS 2
  else
    record hiverc_disabled FAIL 2
  fi
fi
printf 'SET hivevar:i1=first;\n' > "$ARTIFACTS/sql/init1.sql"
printf 'SET hivevar:i2=second;\n' > "$ARTIFACTS/sql/init2.sql"
if run_case init_repeatable 0 \
  "HOME='$ARTIFACTS/rc-home' HIVE_CONF_DIR='$ARTIFACTS/rc-conf' '$BIN' -u 'hive2://$HOST:$PORT/default' -n '$USER' --auth '$AUTH' --output-format csv --no-header -i '$ARTIFACTS/sql/init1.sql' -i '$ARTIFACTS/sql/init2.sql' -f '$ARTIFACTS/sql/init_repeatable.sql'"; then
  irdir="$ARTIFACTS/cases/init_repeatable"
  if [ "$(cat "$irdir/stdout")" = "first,second" ] && [ ! -s "$irdir/stderr" ]; then
    record init_repeatable PASS 0
  else
    printf 'unexpected init_repeatable stdout/stderr\n' >> "$irdir/failure"
    record init_repeatable FAIL 0
  fi
fi

# Live server operation logs (--show-logs), suppression with -S, --progress
# flag plumbing, and !logs / !progress / !set toggles.
if run_case show_logs 0 \
  "hive_cmd -d '$DB' --show-logs --output-format csv --no-header -e 'SELECT count(*) FROM e2e_types'"; then
  ldir="$ARTIFACTS/cases/show_logs"
  if [ "$(cat "$ldir/stdout")" = "22" ] && grep -qi 'INFO' "$ldir/stderr"; then
    record show_logs PASS 0
  else
    printf 'unexpected show_logs output/stderr\n' >> "$ldir/failure"
    record show_logs FAIL 0
  fi
fi
if run_case show_logs_silent 0 \
  "hive_cmd -d '$DB' --show-logs -S --output-format csv --no-header -e 'SELECT count(*) FROM e2e_types'"; then
  lsdir="$ARTIFACTS/cases/show_logs_silent"
  if [ "$(cat "$lsdir/stdout")" = "22" ] && [ ! -s "$lsdir/stderr" ]; then
    record show_logs_silent PASS 0
  else
    printf 'expected empty stderr with -S\n' >> "$lsdir/failure"
    record show_logs_silent FAIL 0
  fi
fi
if run_case progress_flags 0 \
  "hive_cmd --progress always --output-format csv --no-header -e 'SELECT 1' && hive_cmd --progress never --output-format csv --no-header -e 'SELECT 2'"; then
  if [ "$(cat "$ARTIFACTS/cases/progress_flags/stdout")" = "$(printf '1\n2')" ]; then
    record progress_flags PASS 0
  else
    record progress_flags FAIL 0
  fi
fi
if run_case progress_invalid 2 "hive_cmd --progress bogus -e 'SELECT 1'"; then
  if grep -q 'unsupported progress mode' "$ARTIFACTS/cases/progress_invalid/stderr"; then
    record progress_invalid PASS 2
  else
    record progress_invalid FAIL 2
  fi
fi
cat > "$ARTIFACTS/sql/meta_logs_progress.in" <<'EOF'
!logs on
!logs
!progress on
!progress
!set logs off
!set progress off
!set
!logs on
SELECT count(*) FROM e2e_types;
!quit
EOF
if run_case meta_logs_progress 0 \
  "cat '$ARTIFACTS/sql/meta_logs_progress.in' | hive_cmd -d '$DB' --output-format csv --no-header"; then
  mpdir="$ARTIFACTS/cases/meta_logs_progress"
  if [ "$(cat "$mpdir/stdout")" = "22" ] &&
     grep -q 'logs = true' "$mpdir/stderr" &&
     grep -q 'progress = true' "$mpdir/stderr" &&
     grep -q 'logs = false' "$mpdir/stderr" &&
     grep -q 'progress = false' "$mpdir/stderr" &&
     grep -qi 'INFO' "$mpdir/stderr"; then
    record meta_logs_progress PASS 0
  else
    printf 'unexpected meta_logs_progress output/stderr\n' >> "$mpdir/failure"
    record meta_logs_progress FAIL 0
  fi
fi

printf 'ignored\n' > "$ARTIFACTS/pw"
chmod 600 "$ARTIFACTS/pw"
if run_case password_file 0 "hive_cmd -w '$ARTIFACTS/pw' -e 'SELECT 1 AS x'"; then
  record password_file PASS 0
fi
if run_case password_conflict 2 "hive_cmd -p x -w '$ARTIFACTS/pw' -e 'SELECT 1'"; then
  if grep -q 'mutually exclusive' "$ARTIFACTS/cases/password_conflict/stderr"; then
    record password_conflict PASS 2
  else
    record password_conflict FAIL 2
  fi
fi

mkdir -p "$ARTIFACTS/hive-site"
cat > "$ARTIFACTS/hive-site/hive-site.xml" <<EOF
<?xml version="1.0"?>
<configuration>
  <property><name>hive.server2.thrift.port</name><value>$PORT</value></property>
  <property><name>hive.server2.authentication</name><value>$AUTH</value></property>
  <property><name>hive.server2.transport.mode</name><value>binary</value></property>
</configuration>
EOF
run_golden hive_site \
  "HIVE_CONF_DIR='$ARTIFACTS/hive-site' '$BIN' --no-hiverc --host '$HOST' -n '$USER' -e 'SELECT 1 AS site'"

mkdir -p "$ARTIFACTS/hive-site-all"
cat > "$ARTIFACTS/hive-site-all/hive-site.xml" <<EOF
<?xml version="1.0"?>
<configuration>
  <property><name>hive.server2.thrift.port</name><value>$PORT</value></property>
  <property><name>hive.server2.authentication</name><value>$AUTH</value></property>
  <property><name>hive.server2.transport.mode</name><value>all</value></property>
</configuration>
EOF
if run_case hive_site_transport_all 0 \
  "HIVE_CONF_DIR='$ARTIFACTS/hive-site-all' '$BIN' --no-hiverc --host '$HOST' -n '$USER' --output-format csv --no-header -e 'SELECT 1 AS all_mode'"; then
  if [ "$(cat "$ARTIFACTS/cases/hive_site_transport_all/stdout")" = "1" ]; then
    record hive_site_transport_all PASS 0
  else
    record hive_site_transport_all FAIL 0
  fi
fi

# hive-site.xml bind.host fallback and sasl.qop fail-fast validation.
mkdir -p "$ARTIFACTS/empty-home" "$ARTIFACTS/hive-site-bind" "$ARTIFACTS/hive-site-qop"
cat > "$ARTIFACTS/hive-site-bind/hive-site.xml" <<EOF
<?xml version="1.0"?>
<configuration>
  <property><name>hive.server2.thrift.bind.host</name><value>$HOST</value></property>
  <property><name>hive.server2.thrift.port</name><value>$PORT</value></property>
  <property><name>hive.server2.authentication</name><value>$AUTH</value></property>
</configuration>
EOF
if run_case hive_site_bind_host 0 \
  "HIVE_HOST= HIVE_PORT= HIVE_AUTH= HIVE_SERVER2_URL= HIVE_URL= HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/hive-site-bind' '$BIN' --no-hiverc -n '$USER' --output-format csv --no-header -e 'SELECT 1 AS bind_host_ok'"; then
  if [ "$(cat "$ARTIFACTS/cases/hive_site_bind_host/stdout")" = "1" ]; then
    record hive_site_bind_host PASS 0
  else
    record hive_site_bind_host FAIL 0
  fi
fi

cat > "$ARTIFACTS/hive-site-qop/hive-site.xml" <<EOF
<?xml version="1.0"?>
<configuration>
  <property><name>hive.server2.thrift.port</name><value>$PORT</value></property>
  <property><name>hive.server2.authentication</name><value>NONE</value></property>
  <property><name>hive.server2.thrift.sasl.qop</name><value>auth-conf</value></property>
</configuration>
EOF
if run_case hive_site_sasl_qop 2 \
  "HIVE_HOST= HIVE_PORT= HIVE_AUTH= HIVE_TRANSPORT= HIVE_SERVER2_URL= HIVE_URL= HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/hive-site-qop' '$BIN' --no-hiverc --host '$HOST' -n '$USER' -e 'SELECT 1'"; then
  if grep -q 'SASL QOP' "$ARTIFACTS/cases/hive_site_sasl_qop/stderr"; then
    record hive_site_sasl_qop PASS 2
  else
    record hive_site_sasl_qop FAIL 2
  fi
fi

# beeline-hs2-connection.xml defaults and beeline-site.xml named aliases (-c / !connect @alias).
mkdir -p "$ARTIFACTS/beeline-conf"
cat > "$ARTIFACTS/beeline-conf/beeline-hs2-connection.xml" <<EOF
<?xml version="1.0"?>
<configuration>
  <property><name>beeline.hs2.connection.hosts</name><value>$HOST:$PORT</value></property>
  <property><name>beeline.hs2.connection.auth</name><value>$AUTH</value></property>
  <property><name>beeline.hs2.connection.user</name><value>$USER</value></property>
  <property><name>beeline.hs2.connection.hivevar</name><value>from_xml=ok</value></property>
</configuration>
EOF
cat > "$ARTIFACTS/beeline-conf/beeline-site.xml" <<EOF
<?xml version="1.0"?>
<configuration>
  <property><name>beeline.hs2.jdbc.url.e2ealias</name><value>jdbc:hive2://$HOST:$PORT/default;auth=$AUTH</value></property>
</configuration>
EOF
cat > "$ARTIFACTS/sql/beeline_xml.sql" <<'SQL'
SELECT '${hivevar:from_xml}' AS from_xml;
SQL
if run_case beeline_connection_xml 0 \
  "HIVE_HOST= HIVE_PORT= HIVE_AUTH= HIVE_USER= HIVE_SERVER2_URL= HIVE_URL= HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/beeline-conf' '$BIN' --no-hiverc --output-format csv --no-header -f '$ARTIFACTS/sql/beeline_xml.sql'"; then
  if [ "$(cat "$ARTIFACTS/cases/beeline_connection_xml/stdout")" = "ok" ]; then
    record beeline_connection_xml PASS 0
  else
    record beeline_connection_xml FAIL 0
  fi
fi
if run_case beeline_alias 0 \
  "HIVE_HOST= HIVE_PORT= HIVE_AUTH= HIVE_SERVER2_URL= HIVE_URL= HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/beeline-conf' '$BIN' --no-hiverc -c e2ealias -n '$USER' --output-format csv --no-header -e 'SELECT 1 AS alias_ok'"; then
  if [ "$(cat "$ARTIFACTS/cases/beeline_alias/stdout")" = "1" ]; then
    record beeline_alias PASS 0
  else
    record beeline_alias FAIL 0
  fi
fi
if run_case beeline_alias_unknown 2 \
  "HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/beeline-conf' '$BIN' --no-hiverc -c no_such_alias -e 'SELECT 1'"; then
  if grep -q 'unknown connection alias' "$ARTIFACTS/cases/beeline_alias_unknown/stderr"; then
    record beeline_alias_unknown PASS 2
  else
    record beeline_alias_unknown FAIL 2
  fi
fi

# Markdown output format (GFM escaping, wide chars, md alias, --no-header,
# --max-column-width, and --max-width).
cat > "$ARTIFACTS/sql/markdown.sql" <<'SQL'
SELECT 17 AS id, 'a|b' AS p, 'c\\d' AS bs, 'x\ny' AS nl, '中文😀' AS wide;
SQL
cat > "$ARTIFACTS/expected_md.txt" <<'EOF'
| id  | p    | bs   | nl     | wide   |
| --: | ---- | ---- | ------ | ------ |
|  17 | a\|b | c\\d | x<br>y | 中文😀 |
|   2 | ok  |
| id  | long… |
| --: | ----- |
|   1 | abcd… |
| id  | long_col   |
| --: | ---------- |
|   1 | abcdefghi… |
EOF
if run_case markdown_output 0 \
  "hive_cmd --output-format md -f '$ARTIFACTS/sql/markdown.sql' && hive_cmd --output-format markdown --no-header -e \"SELECT 2 AS id, 'ok' AS s\" && hive_cmd --output-format markdown --max-column-width 5 -e \"SELECT 1 AS id, 'abcdefgh' AS long_col\" && hive_cmd --output-format markdown --max-width 20 -e \"SELECT 1 AS id, 'abcdefghijklmnopqrstuvwxyz' AS long_col\""; then
  if diff -u "$ARTIFACTS/expected_md.txt" "$ARTIFACTS/cases/markdown_output/stdout" > "$ARTIFACTS/cases/markdown_output/diff"; then
    rm -f "$ARTIFACTS/cases/markdown_output/diff"
    record markdown_output PASS 0
  else
    printf 'unexpected markdown_output stdout (see diff)\n' >> "$ARTIFACTS/cases/markdown_output/failure"
    record markdown_output FAIL 0
  fi
fi

# Streaming markdown crosses the 1000-row buffer without reblocking or truncating.
run_case markdown_stream 0 \
  "hive_cmd --output-format markdown --stream --fetch-size 7 -e \"SELECT explode(array(\$(seq -s, 0 1099))) AS n\""
if [ "$(cat "$ARTIFACTS/cases/markdown_stream/exit" 2>/dev/null)" = 0 ]; then
  mdir="$ARTIFACTS/cases/markdown_stream"
  total=$(wc -l < "$mdir/stdout" | tr -d ' ')
  headers=$(grep -c '^| n   |$' "$mdir/stdout")
  seps=$(grep -c '^| --: |$' "$mdir/stdout")
  last=$(tail -1 "$mdir/stdout" | tr -d ' |')
  if [ "$total" = 1102 ] && [ "$headers" = 1 ] && [ "$seps" = 1 ] && [ "$last" = 1099 ] && ! grep -q '…' "$mdir/stdout"; then
    record markdown_stream PASS 0
  else
    printf 'markdown stream mismatch: total=%s headers=%s seps=%s last=%s\n' "$total" "$headers" "$seps" "$last" >> "$mdir/failure"
    record markdown_stream FAIL 0
  fi
fi

# DSV output format (default '|' delimiter, quoting, and '\x01' escape).
if run_case dsv_output 0 \
  "hive_cmd --output-format dsv -e \"SELECT 1 AS x, 'a|b' AS s, true AS b, NULL AS n\" && hive_cmd --output-format dsv --delimiter-for-dsv '\\x01' --no-header -e \"SELECT 'foo' AS a, 'bar' AS b\""; then
  expected_dsv=$(printf 'x|s|b|n\n1|"a|b"|true|NULL\nfoo\001bar\n')
  actual_dsv=$(cat "$ARTIFACTS/cases/dsv_output/stdout")
  if [ "$actual_dsv" = "$expected_dsv" ]; then
    record dsv_output PASS 0
  else
    printf 'unexpected dsv_output stdout\n' >> "$ARTIFACTS/cases/dsv_output/failure"
    record dsv_output FAIL 0
  fi
fi

# -o / --output-file writes query results to a file while keeping stdout empty.
if run_case output_file 0 \
  "hive_cmd --output-format csv --no-header -o '$ARTIFACTS/out_file.csv' -e \"SELECT 1 AS a, 'ok' AS b\""; then
  if [ ! -s "$ARTIFACTS/cases/output_file/stdout" ] &&
     [ "$(cat "$ARTIFACTS/out_file.csv")" = "1,ok" ]; then
    record output_file PASS 0
  else
    printf 'unexpected output_file stdout or file contents\n' >> "$ARTIFACTS/cases/output_file/failure"
    record output_file FAIL 0
  fi
fi

# HIVE_OUTPUT_FORMAT env var and hive.cli.print.header awareness (startup + dynamic SET).
if run_case env_format_and_header 0 \
  "HIVE_OUTPUT_FORMAT=csv hive_cmd -S -e \"SELECT 1 AS a, 'hi' AS b\" && HIVE_OUTPUT_FORMAT=csv hive_cmd -S --output-format csv --hiveconf hive.cli.print.header=false -e 'SELECT 10 AS a; SET hive.cli.print.header=true; SELECT 20 AS b; SET hive.cli.print.header=false; SELECT 30 AS c;' && hive_cmd -S --output-format csv --no-header -e 'SELECT 40 AS d; SET hive.cli.print.header=true; SELECT 50 AS e;'"; then
  if [ "$(cat "$ARTIFACTS/cases/env_format_and_header/stdout")" = "$(printf 'a,b\n1,hi\n10\nb\n20\n30\n40\n50')" ]; then
    record env_format_and_header PASS 0
  else
    printf 'unexpected env_format_and_header output\n' >> "$ARTIFACTS/cases/env_format_and_header/failure"
    record env_format_and_header FAIL 0
  fi
fi

# Strip table.column prefixes by default, preserve on collisions, and honor
# --show-table-prefix / !set tableprefix on|off.
cat > "$ARTIFACTS/sql/table_prefix.in" <<'SQL'
!set outputformat csv
!set tableprefix on
SELECT * FROM e2e_types WHERE id = 1;
!set tableprefix off
SELECT * FROM e2e_types WHERE id = 1;
SQL
if run_case table_prefix_headers 0 \
  "hive_cmd -d '$DB' -S --hiveconf hive.resultset.use.unique.column.names=true --output-format csv -e 'SELECT * FROM e2e_types WHERE id = 1' && hive_cmd -d '$DB' -S --hiveconf hive.resultset.use.unique.column.names=true --output-format jsonl -e 'SELECT * FROM e2e_types WHERE id = 1' && hive_cmd -d '$DB' -S --hiveconf hive.resultset.use.unique.column.names=true --output-format csv -e 'SELECT a.*, b.* FROM e2e_types a JOIN (SELECT id, s AS s2 FROM e2e_types WHERE id = 1) b ON a.id = b.id' && hive_cmd -d '$DB' -S --hiveconf hive.resultset.use.unique.column.names=true --show-table-prefix --output-format csv -e 'SELECT * FROM e2e_types WHERE id = 1' && hive_cmd -d '$DB' -S --hiveconf hive.resultset.use.unique.column.names=true -f '$ARTIFACTS/sql/table_prefix.in'"; then
  expected_tp=$(printf 'id,s,d\n1,v1,1.1\n{"id": 1, "s": "v1", "d": 1.1}\na.id,s,d,b.id,s2\n1,v1,1.1,1,v1\ne2e_types.id,e2e_types.s,e2e_types.d\n1,v1,1.1\ne2e_types.id,e2e_types.s,e2e_types.d\n1,v1,1.1\nid,s,d\n1,v1,1.1')
  if [ "$(cat "$ARTIFACTS/cases/table_prefix_headers/stdout")" = "$expected_tp" ]; then
    record table_prefix_headers PASS 0
  else
    printf 'unexpected table_prefix_headers stdout\n' >> "$ARTIFACTS/cases/table_prefix_headers/failure"
    record table_prefix_headers FAIL 0
  fi
fi

# --max-width caps total rendered table width.
if run_case max_width 0 \
  "hive_cmd --max-width 25 -e \"SELECT 1 AS id, 'abcdefghijklmnopqrstuvwxyz0123456789' AS long_col\""; then
  mwdir="$ARTIFACTS/cases/max_width"
  max_len=$(
    for loc in C.UTF-8 en_US.UTF-8 "${LANG:-}"; do
      [ -n "$loc" ] || continue
      LC_ALL="$loc"
      _probe='…'
      if [ "${#_probe}" -eq 1 ]; then
        break
      fi
    done
    max=0
    while IFS= read -r line; do
      n=${#line}
      [ "$n" -gt "$max" ] && max=$n
    done < "$mwdir/stdout"
    printf '%d' "$max"
  )
  if [ "$max_len" -gt 0 ] && [ "$max_len" -le 25 ] && grep -q '…' "$mwdir/stdout"; then
    record max_width PASS 0
  else
    printf 'max_width exceeded: max_len=%s\n' "$max_len" >> "$mwdir/failure"
    record max_width FAIL 0
  fi
fi

# Tier 2 meta commands: !describe formatted/extended, !sh, !rehash, !script, !reset, !reconnect, !connect.
cat > "$ARTIFACTS/sql/meta_tier2.in" <<EOF
!describe formatted e2e_types
!describe extended e2e_types
!sh echo hello_from_sh
!rehash
!script $ARTIFACTS/recorded.sql
SELECT 11 AS recorded_one;
!script off
SELECT 22 AS unrecorded_two;
SELECT
!reset
SELECT 33 AS after_reset;
!reconnect
SELECT 44 AS after_reconnect;
!connect hive2://$HOST:$PORT/$DB;auth=$AUTH $USER
SELECT 55 AS after_connect;
!connect @e2ealias $USER
SELECT 66 AS after_alias_connect;
!quit
EOF
if run_case meta_tier2 0 \
  "HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/beeline-conf' cat '$ARTIFACTS/sql/meta_tier2.in' | HOME='$ARTIFACTS/empty-home' HIVE_CONF_DIR='$ARTIFACTS/beeline-conf' hive_cmd -d '$DB'"; then
  m2dir="$ARTIFACTS/cases/meta_tier2"
  if grep -q 'Detailed Table Information' "$m2dir/stdout" &&
     grep -q 'hello_from_sh' "$m2dir/stdout" &&
     grep -q 'recorded_one' "$m2dir/stdout" &&
     grep -q 'unrecorded_two' "$m2dir/stdout" &&
     grep -q 'after_reset' "$m2dir/stdout" &&
     grep -q 'after_reconnect' "$m2dir/stdout" &&
     grep -q 'after_connect' "$m2dir/stdout" &&
     grep -q 'after_alias_connect' "$m2dir/stdout" &&
     grep -q 'Rehashed:' "$m2dir/stderr" &&
     grep -q 'Reconnected to' "$m2dir/stderr" &&
     grep -q 'Connected to' "$m2dir/stderr" &&
     grep -q 'SELECT 11 AS recorded_one;' "$ARTIFACTS/recorded.sql" &&
     ! grep -q 'unrecorded_two' "$ARTIFACTS/recorded.sql"; then
    record meta_tier2 PASS 0
  else
    printf 'unexpected meta_tier2 output/stderr/script\n' >> "$m2dir/failure"
    record meta_tier2 FAIL 0
  fi
fi

run_golden protocol_v6 "hive_cmd --protocol v6 -e 'SELECT 1 AS x'"

run_case blob_rowset 0 \
  "hive_cmd -d '$DB' --fetch-size 2 --verbose -e 'SET hive.server2.thrift.resultset.serialize.in.tasks=true; SELECT id, s FROM e2e_types WHERE id IN (0,1,2) ORDER BY id'"
if [ "$(cat "$ARTIFACTS/cases/blob_rowset/exit" 2>/dev/null)" = 0 ]; then
  if grep -qE 'blob=[1-9]' "$ARTIFACTS/cases/blob_rowset/stderr"; then
    golden_check blob_rowset
  else
    printf 'blob rowset was not used\n' >> "$ARTIFACTS/cases/blob_rowset/failure"
    record blob_rowset FAIL 0
  fi
fi

if [ "$SLOW" = "1" ]; then
  cdir="$ARTIFACTS/cases/cancel"
  mkdir -p "$cdir"
  (
    "$BIN" --no-hiverc -u "hive2://$HOST:$PORT/default" -n "$USER" --auth "$AUTH" -d "$DB" \
      -e "SELECT count(*) FROM e2e_types a CROSS JOIN e2e_types b CROSS JOIN e2e_types c CROSS JOIN e2e_types d" \
      >"$cdir/stdout" 2>"$cdir/stderr" &
    pid=$!
    sleep 1
    kill -INT "$pid" 2>/dev/null || true
    wait "$pid"
    echo $? > "$cdir/exit"
  )
  code=$(cat "$cdir/exit")
  if [ "$code" = 130 ] && grep -q 'Query canceled' "$cdir/stderr"; then
    record cancel PASS 130
  else
    record cancel FAIL "$code"
  fi
else
  record cancel SKIP 0
fi

# Interactive help system (v1): CLI --help, overview, 7 topics, unknown topic,
# unknown command hint, multi-line SQL guard, stdout/!record/!script isolation,
# and interactive REPL startup hint + Tab completion.
check_help_format() {
  local file=$1 max_lines=${2:-0}
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$file" "$max_lines" <<'PY'
import sys, unicodedata

path, max_lines = sys.argv[1], int(sys.argv[2])
text = open(path, "r", encoding="utf-8").read()
lines = text.splitlines()
if not lines:
    print("empty help output", file=sys.stderr)
    sys.exit(1)
if max_lines > 0 and len(lines) > max_lines:
    print(f"too many lines: {len(lines)} > {max_lines}", file=sys.stderr)
    sys.exit(1)
for idx, line in enumerate(lines, 1):
    w = 0
    for ch in line:
        cp = ord(ch)
        if cp < 0x20 or cp == 0x7F:
            print(f"control char U+{cp:04X} on line {idx}: {line!r}", file=sys.stderr)
            sys.exit(1)
        ea = unicodedata.east_asian_width(ch)
        w += 2 if ea in ("W", "F") else 1
    if w > 80:
        print(f"line {idx} width {w} > 80: {line!r}", file=sys.stderr)
        sys.exit(1)
PY
  else
    local count=0
    while IFS= read -r line; do
      count=$((count + 1))
      if [ "${#line}" -gt 80 ]; then
        printf 'line %d exceeds 80 chars\n' "$count" >&2
        return 1
      fi
    done < "$file"
    if [ "$max_lines" -gt 0 ] && [ "$count" -gt "$max_lines" ]; then
      printf 'too many lines: %d > %d\n' "$count" "$max_lines" >&2
      return 1
    fi
  fi
}

if run_case help_cli_usage 0 \
  "'$BIN' --help > '$ARTIFACTS/cli_help.txt' && '$BIN' shim --help > '$ARTIFACTS/shim_help.txt'"; then
  hcdir="$ARTIFACTS/cases/help_cli_usage"
  if grep -Fq 'hive-go help [topic]' "$ARTIFACTS/cli_help.txt" &&
     grep -q '^Interactive help:' "$ARTIFACTS/cli_help.txt" &&
     grep -Fq '!hints' "$ARTIFACTS/cli_help.txt" &&
     grep -Fq 'help("topic")' "$ARTIFACTS/cli_help.txt" &&
     grep -Fq 'Topics: connect, describe, output, script, set, shell, sql' "$ARTIFACTS/cli_help.txt" &&
     check_help_format "$ARTIFACTS/cli_help.txt" 0 2>>"$hcdir/failure" &&
     ! grep -q 'Interactive help:' "$ARTIFACTS/shim_help.txt"; then
    record help_cli_usage PASS 0
  else
    printf 'unexpected help_cli_usage output\n' >> "$hcdir/failure"
    record help_cli_usage FAIL 0
  fi
fi

if run_case help_overview 0 \
  "hive_cmd -S -e '!help' > '$ARTIFACTS/help_ov_out1' 2> '$ARTIFACTS/help_ov_1' && hive_cmd -S -e '!H' > '$ARTIFACTS/help_ov_out2' 2> '$ARTIFACTS/help_ov_2' && hive_cmd -S -e '!?' > '$ARTIFACTS/help_ov_out3' 2> '$ARTIFACTS/help_ov_3' && hive_cmd -S -e 'HELP' > '$ARTIFACTS/help_ov_out4' 2> '$ARTIFACTS/help_ov_4' && hive_cmd -S -e 'help;' > '$ARTIFACTS/help_ov_out5' 2> '$ARTIFACTS/help_ov_5' && hive_cmd -S -e 'help()' > '$ARTIFACTS/help_ov_out6' 2> '$ARTIFACTS/help_ov_6' && hive_cmd -S -e 'HELP();' > '$ARTIFACTS/help_ov_out7' 2> '$ARTIFACTS/help_ov_7'"; then
  hodir="$ARTIFACTS/cases/help_overview"
  ho_ok=1
  for n in 1 2 3 4 5 6 7; do
    if [ -s "$ARTIFACTS/help_ov_out$n" ]; then
      printf 'help_ov_out%d was not empty\n' "$n" >> "$hodir/failure"
      ho_ok=0
    fi
  done
  for n in 2 3 4 5 6 7; do
    if ! diff -u "$ARTIFACTS/help_ov_1" "$ARTIFACTS/help_ov_$n" >> "$hodir/failure"; then
      ho_ok=0
    fi
  done
  if ! check_help_format "$ARTIFACTS/help_ov_1" 0 2>>"$hodir/failure"; then
    ho_ok=0
  fi
  for token in \
    '!schemas' '!tables' '!describe' '!columns' '!rehash' '!dbinfo' \
    '!connect' '!reconnect' '!outputformat' '!record' '!script' \
    '!set' '!delimiter' '!fetchsize' '!verbose' '!timing' '!logs' '!progress' \
    '!run' '!source' '!edit' '!e' '!history' '!hints' '!reset' '!sh' '!help' '!h' '!?' \
    '!quit' '!q' '!exit' 'help("t")' \
    'Help topics:' 'More help:' \
    'connect' 'describe' 'output' 'script' 'set' 'shell' 'sql'; do
    if ! grep -Fq -- "$token" "$ARTIFACTS/help_ov_1"; then
      printf 'help overview missing %s\n' "$token" >> "$hodir/failure"
      ho_ok=0
    fi
  done
  if [ "$ho_ok" = 1 ]; then
    record help_overview PASS 0
  else
    record help_overview FAIL 0
  fi
fi

if run_case help_topics 0 \
  "for t in connect describe output script set shell sql; do hive_cmd -S -e \"!help \$t\" > '$ARTIFACTS/help_topic_out_'\$t 2> '$ARTIFACTS/help_topic_'\$t || exit 1; done && hive_cmd -S -e 'help connect;' > '$ARTIFACTS/help_topic_bare_out' 2> '$ARTIFACTS/help_topic_bare_connect' && hive_cmd -S -e 'HELP CONNECT;' > '$ARTIFACTS/help_topic_upper_out' 2> '$ARTIFACTS/help_topic_upper_connect' && hive_cmd -S -e '!? CONNECT' > '$ARTIFACTS/help_topic_bangq_out' 2> '$ARTIFACTS/help_topic_bangq_connect' && hive_cmd -S -e 'help(\"sql\")' > '$ARTIFACTS/help_topic_call_dq_out' 2> '$ARTIFACTS/help_topic_call_dq_sql' && hive_cmd -S -e \"help('sql');\" > '$ARTIFACTS/help_topic_call_sq_out' 2> '$ARTIFACTS/help_topic_call_sq_sql' && hive_cmd -S -e 'HELP(\"SQL\");' > '$ARTIFACTS/help_topic_call_up_out' 2> '$ARTIFACTS/help_topic_call_up_sql'"; then
  htdir="$ARTIFACTS/cases/help_topics"
  ht_ok=1
  for t in connect describe output script set shell sql; do
    if [ -s "$ARTIFACTS/help_topic_out_$t" ]; then
      printf 'topic %s wrote to stdout\n' "$t" >> "$htdir/failure"
      ht_ok=0
    fi
    if ! grep -Fq "Help: $t" "$ARTIFACTS/help_topic_$t" ||
       ! grep -Fq "Usage:" "$ARTIFACTS/help_topic_$t" ||
       ! grep -Fq "Notes:" "$ARTIFACTS/help_topic_$t" ||
       ! grep -Fq "Examples:" "$ARTIFACTS/help_topic_$t" ||
       ! grep -Fq "Related:" "$ARTIFACTS/help_topic_$t" ||
       ! check_help_format "$ARTIFACTS/help_topic_$t" 45 2>>"$htdir/failure"; then
      printf 'topic %s failed format/content checks\n' "$t" >> "$htdir/failure"
      ht_ok=0
    fi
  done
  if [ -s "$ARTIFACTS/help_topic_bare_out" ] ||
     [ -s "$ARTIFACTS/help_topic_upper_out" ] ||
     [ -s "$ARTIFACTS/help_topic_bangq_out" ] ||
     [ -s "$ARTIFACTS/help_topic_call_dq_out" ] ||
     [ -s "$ARTIFACTS/help_topic_call_sq_out" ] ||
     [ -s "$ARTIFACTS/help_topic_call_up_out" ] ||
     ! diff -u "$ARTIFACTS/help_topic_connect" "$ARTIFACTS/help_topic_bare_connect" >> "$htdir/failure" ||
     ! diff -u "$ARTIFACTS/help_topic_connect" "$ARTIFACTS/help_topic_upper_connect" >> "$htdir/failure" ||
     ! diff -u "$ARTIFACTS/help_topic_connect" "$ARTIFACTS/help_topic_bangq_connect" >> "$htdir/failure" ||
     ! diff -u "$ARTIFACTS/help_topic_sql" "$ARTIFACTS/help_topic_call_dq_sql" >> "$htdir/failure" ||
     ! diff -u "$ARTIFACTS/help_topic_sql" "$ARTIFACTS/help_topic_call_sq_sql" >> "$htdir/failure" ||
     ! diff -u "$ARTIFACTS/help_topic_sql" "$ARTIFACTS/help_topic_call_up_sql" >> "$htdir/failure"; then
    ht_ok=0
  fi
  if [ "$ht_ok" = 1 ]; then
    record help_topics PASS 0
  else
    record help_topics FAIL 0
  fi
fi

# Standalone offline subcommand `hive-go help [topic]`: must work without
# connecting to HiveServer2 or loading .hiverc, writing to stdout (exit 0) or
# stderr on errors (exit 2), and matching !help output byte-for-byte.
mkdir -p "$ARTIFACTS/offline-home"
printf 'SET hivevar:broken=${hivevar:nope};\n' > "$ARTIFACTS/offline-home/.hiverc"
if run_case help_offline_subcommand 0 \
  "HOME='$ARTIFACTS/offline-home' HIVE_HOST=127.0.0.1 HIVE_PORT=1 HIVE_SERVER2_URL='hive2://127.0.0.1:1/default' '$BIN' help > '$ARTIFACTS/help_off_ov' 2> '$ARTIFACTS/help_off_ov.err' && for t in connect describe output script set shell sql; do HOME='$ARTIFACTS/offline-home' HIVE_HOST=127.0.0.1 HIVE_PORT=1 HIVE_SERVER2_URL='hive2://127.0.0.1:1/default' '$BIN' help \"\$t\" > '$ARTIFACTS/help_off_topic_'\$t 2> '$ARTIFACTS/help_off_topic_'\$t'.err' || exit 1; done && HOME='$ARTIFACTS/offline-home' HIVE_HOST=127.0.0.1 HIVE_PORT=1 '$BIN' help CONNECT > '$ARTIFACTS/help_off_upper' 2> '$ARTIFACTS/help_off_upper.err'"; then
  hofdir="$ARTIFACTS/cases/help_offline_subcommand"
  hof_ok=1
  if [ -s "$ARTIFACTS/help_off_ov.err" ] || [ -s "$ARTIFACTS/help_off_upper.err" ] ||
     ! check_help_format "$ARTIFACTS/help_off_ov" 0 2>>"$hofdir/failure" ||
     ! diff -u "$ARTIFACTS/help_ov_1" "$ARTIFACTS/help_off_ov" >> "$hofdir/failure" ||
     ! diff -u "$ARTIFACTS/help_topic_connect" "$ARTIFACTS/help_off_upper" >> "$hofdir/failure"; then
    hof_ok=0
  fi
  for t in connect describe output script set shell sql; do
    if [ -s "$ARTIFACTS/help_off_topic_${t}.err" ] ||
       ! check_help_format "$ARTIFACTS/help_off_topic_$t" 45 2>>"$hofdir/failure" ||
       ! diff -u "$ARTIFACTS/help_topic_$t" "$ARTIFACTS/help_off_topic_$t" >> "$hofdir/failure"; then
      hof_ok=0
    fi
  done
  if [ "$hof_ok" = 1 ]; then
    record help_offline_subcommand PASS 0
  else
    record help_offline_subcommand FAIL 0
  fi
fi

if run_case help_offline_errors 0 \
  "HOME='$ARTIFACTS/offline-home' HIVE_HOST=127.0.0.1 HIVE_PORT=1 '$BIN' help no_such_topic > '$ARTIFACTS/help_off_unk.out' 2> '$ARTIFACTS/help_off_unk.err'; rc1=\$?; HOME='$ARTIFACTS/offline-home' HIVE_HOST=127.0.0.1 HIVE_PORT=1 '$BIN' help connect extra > '$ARTIFACTS/help_off_extra.out' 2> '$ARTIFACTS/help_off_extra.err'; rc2=\$?; HOME='$ARTIFACTS/offline-home' HIVE_HOST=127.0.0.1 HIVE_PORT=1 '$BIN' help conenct > '$ARTIFACTS/help_off_typo.out' 2> '$ARTIFACTS/help_off_typo.err'; rc3=\$?; [ \"\$rc1\" = 2 ] && [ \"\$rc2\" = 2 ] && [ \"\$rc3\" = 2 ]"; then
  hoedir="$ARTIFACTS/cases/help_offline_errors"
  if [ ! -s "$ARTIFACTS/help_off_unk.out" ] &&
     [ ! -s "$ARTIFACTS/help_off_extra.out" ] &&
     [ ! -s "$ARTIFACTS/help_off_typo.out" ] &&
     grep -Fq 'unknown help topic "no_such_topic"' "$ARTIFACTS/help_off_unk.err" &&
     ! grep -Fq 'Did you mean' "$ARTIFACTS/help_off_unk.err" &&
     grep -Fq 'Available topics: connect, describe, output, script, set, shell, sql' "$ARTIFACTS/help_off_unk.err" &&
     grep -Fq 'unknown help topic "conenct"' "$ARTIFACTS/help_off_typo.err" &&
     grep -Fq 'Did you mean connect?' "$ARTIFACTS/help_off_typo.err" &&
     grep -Fq 'Available topics: connect, describe, output, script, set, shell, sql' "$ARTIFACTS/help_off_typo.err" &&
     grep -Fq 'unexpected argument' "$ARTIFACTS/help_off_extra.err"; then
    record help_offline_errors PASS 0
  else
    printf 'unexpected help_offline_errors output\n' >> "$hoedir/failure"
    record help_offline_errors FAIL 0
  fi
fi

if run_case help_unknown_topic 1 "hive_cmd -e '!help no_such_topic'"; then
  hutdir="$ARTIFACTS/cases/help_unknown_topic"
  if [ ! -s "$hutdir/stdout" ] &&
     grep -Fq 'unknown help topic "no_such_topic"' "$hutdir/stderr" &&
     ! grep -Fq 'Did you mean' "$hutdir/stderr" &&
     grep -Fq 'Available topics: connect, describe, output, script, set, shell, sql' "$hutdir/stderr"; then
    record help_unknown_topic PASS 1
  else
    printf 'unexpected help_unknown_topic output\n' >> "$hutdir/failure"
    record help_unknown_topic FAIL 1
  fi
fi

cat > "$ARTIFACTS/sql/help_unknown_force.sql" <<'SQL'
!help no_such_topic
help also_missing;
SELECT 42 AS after_unknown_help;
SQL
if run_case help_unknown_force 1 \
  "hive_cmd --force --output-format csv --no-header -f '$ARTIFACTS/sql/help_unknown_force.sql'"; then
  hufdir="$ARTIFACTS/cases/help_unknown_force"
  if [ "$(cat "$hufdir/stdout")" = "42" ] &&
     grep -Fq 'unknown help topic "no_such_topic"' "$hufdir/stderr" &&
     grep -Fq 'unknown help topic "also_missing"' "$hufdir/stderr" &&
     grep -Fq 'Available topics: connect, describe, output, script, set, shell, sql' "$hufdir/stderr"; then
    record help_unknown_force PASS 1
  else
    printf 'unexpected help_unknown_force output\n' >> "$hufdir/failure"
    record help_unknown_force FAIL 1
  fi
fi

if run_case help_unknown_command 1 "hive_cmd -e '!no_such_cmd'"; then
  hucdir="$ARTIFACTS/cases/help_unknown_command"
  if [ ! -s "$hucdir/stdout" ] &&
     grep -Fq 'unknown command "!no_such_cmd" (try !help for all commands, or !help <topic>)' "$hucdir/stderr" &&
     ! grep -Fq 'Did you mean' "$hucdir/stderr"; then
    record help_unknown_command PASS 1
  else
    printf 'unexpected help_unknown_command output\n' >> "$hucdir/failure"
    record help_unknown_command FAIL 1
  fi
fi

# Help v2: spell suggestions for unknown ! commands and help topics (including
# case-insensitivity, tie-breaking, and --force aggregation).
cat > "$ARTIFACTS/sql/help_spell_force.sql" <<'SQL'
!histroy
!HISTROY
!qut
!help conenct
!help st
SELECT 123 AS after_spell;
SQL
if run_case help_spell_suggestions 1 \
  "hive_cmd --force --output-format csv --no-header -f '$ARTIFACTS/sql/help_spell_force.sql'"; then
  hssdir="$ARTIFACTS/cases/help_spell_suggestions"
  if [ "$(cat "$hssdir/stdout")" = "123" ] &&
     grep -Fq 'unknown command "!histroy" (try !help for all commands, or !help <topic>)' "$hssdir/stderr" &&
     grep -Fq 'unknown command "!HISTROY" (try !help for all commands, or !help <topic>)' "$hssdir/stderr" &&
     [ "$(grep -Fc 'Did you mean !history?' "$hssdir/stderr")" = "2" ] &&
     grep -Fq 'Did you mean !quit?' "$hssdir/stderr" &&
     grep -Fq 'unknown help topic "conenct"' "$hssdir/stderr" &&
     grep -Fq 'Did you mean connect?' "$hssdir/stderr" &&
     grep -Fq 'unknown help topic "st"' "$hssdir/stderr" &&
     grep -Fq 'Did you mean set?' "$hssdir/stderr"; then
    record help_spell_suggestions PASS 1
  else
    printf 'unexpected help_spell_suggestions output\n' >> "$hssdir/failure"
    record help_spell_suggestions FAIL 1
  fi
fi

# Help v2: local meta-command validation errors attach a one-line Hint pointer
# to the matching topic, preserve exit code 1 and --force semantics, and never
# alter HiveServer2 SQL errors.
cat > "$ARTIFACTS/sql/help_error_hints.sql" <<'SQL'
!outputformat bad
!outputformat
!set foo 1
!set fetchsize 0
!connect @nope
!connect
!describe
!run
!sh
!hints extra
SELECT * FROM no_such_table_hint_e2e;
SELECT 99 AS after_hints_err;
SQL
if run_case help_error_hints 1 \
  "hive_cmd --force --output-format csv --no-header -f '$ARTIFACTS/sql/help_error_hints.sql'"; then
  hehdir="$ARTIFACTS/cases/help_error_hints"
  if [ "$(cat "$hehdir/stdout")" = "99" ] &&
     grep -Fq 'unsupported output format "bad"' "$hehdir/stderr" &&
     grep -Fq 'Hint: run !help output ' "$hehdir/stderr" &&
     grep -Fq 'unknown setting "foo"' "$hehdir/stderr" &&
     grep -Fq 'fetchsize must be a positive integer' "$hehdir/stderr" &&
     grep -Fq 'Hint: run !help set ' "$hehdir/stderr" &&
     grep -Fq 'unknown connection alias "nope"' "$hehdir/stderr" &&
     grep -Fq 'usage: !connect <url|@alias> [user] [pass]' "$hehdir/stderr" &&
     grep -Fq 'Hint: run !help connect ' "$hehdir/stderr" &&
     grep -Fq 'Hint: run !help describe ' "$hehdir/stderr" &&
     grep -Fq 'Hint: run !help script ' "$hehdir/stderr" &&
     grep -Fq 'Hint: run !help shell ' "$hehdir/stderr" &&
     grep -Fq 'Table not found' "$hehdir/stderr" &&
     ! grep -A1 'Table not found' "$hehdir/stderr" | grep -Fq 'Hint: run !help'; then
    record help_error_hints PASS 1
  else
    printf 'unexpected help_error_hints output\n' >> "$hehdir/failure"
    record help_error_hints FAIL 1
  fi
fi

# Help v2: malformed help(...) calls fail locally with usage + !help hint and
# are never sent as SQL to HiveServer2.
cat > "$ARTIFACTS/sql/help_call_bad.sql" <<'SQL'
help("a","b")
help("sql
help('sql")
help(sql)
help("")
SELECT 88 AS after_bad_help_call;
SQL
if run_case help_call_errors 1 \
  "hive_cmd --force --output-format csv --no-header -f '$ARTIFACTS/sql/help_call_bad.sql'"; then
  hcedir="$ARTIFACTS/cases/help_call_errors"
  if [ "$(cat "$hcedir/stdout")" = "88" ] &&
     [ "$(grep -Fc 'usage: help() or help("<topic>")' "$hcedir/stderr")" = "5" ] &&
     [ "$(grep -Fc 'Hint: run !help for all commands and topics.' "$hcedir/stderr")" = "5" ] &&
     ! grep -qi 'ParseException\|SemanticException\|sqlState=' "$hcedir/stderr"; then
    record help_call_errors PASS 1
  else
    printf 'unexpected help_call_errors output\n' >> "$hcedir/failure"
    record help_call_errors FAIL 1
  fi
fi

# Help v2: !hints command works in script mode (even with -S), writes to stderr
# only, stays within <= 8 lines and 80 columns with no control chars.
if run_case help_hints_cmd 0 "hive_cmd -S -e '!hints'"; then
  hhdir="$ARTIFACTS/cases/help_hints_cmd"
  if [ ! -s "$hhdir/stdout" ] &&
     check_help_format "$hhdir/stderr" 8 2>>"$hhdir/failure" &&
     grep -Fq 'Next steps:' "$hhdir/stderr" &&
     grep -Fq '!help [topic]' "$hhdir/stderr" &&
     grep -Fq 'SELECT 1;' "$hhdir/stderr" &&
     grep -Fq '!tables / !describe' "$hhdir/stderr" &&
     grep -Fq '!outputformat' "$hhdir/stderr" &&
     grep -Fq '!help script' "$hhdir/stderr"; then
    record help_hints_cmd PASS 0
  else
    printf 'unexpected help_hints_cmd output\n' >> "$hhdir/failure"
    record help_hints_cmd FAIL 0
  fi
fi

cat > "$ARTIFACTS/sql/help_multiline.sql" <<'SQL'
SELECT
  'ok' AS
help
;
SELECT
/*
help
help("sql")
*/
1 AS n;
SELECT
  'help("sql")'
AS s;
SQL
if run_case help_multiline_sql 0 \
  "hive_cmd -S --output-format csv -f '$ARTIFACTS/sql/help_multiline.sql'"; then
  hmdir="$ARTIFACTS/cases/help_multiline_sql"
  if [ "$(cat "$hmdir/stdout")" = "$(printf 'help\nok\nn\n1\ns\n"help(""sql"")"')" ] &&
     [ ! -s "$hmdir/stderr" ]; then
    record help_multiline_sql PASS 0
  else
    printf 'unexpected help_multiline_sql output\n' >> "$hmdir/failure"
    record help_multiline_sql FAIL 0
  fi
fi

cat > "$ARTIFACTS/sql/help_isolation.in" <<EOF
!record $ARTIFACTS/help_record.csv
!script $ARTIFACTS/help_script.sql
!help
!help connect
!hints
help output;
help("sql");
SELECT 77 AS isolated_val;
!record off
!script off
EOF
if run_case help_isolation 0 \
  "cat '$ARTIFACTS/sql/help_isolation.in' | hive_cmd -S --output-format csv --no-header"; then
  hidir="$ARTIFACTS/cases/help_isolation"
  if [ "$(cat "$hidir/stdout")" = "77" ] &&
     [ "$(cat "$ARTIFACTS/help_record.csv")" = "77" ] &&
     [ "$(cat "$ARTIFACTS/help_script.sql")" = "SELECT 77 AS isolated_val;" ] &&
     grep -Fq 'Help: connect' "$hidir/stderr" &&
     grep -Fq 'Help: output' "$hidir/stderr" &&
     grep -Fq 'Help: sql' "$hidir/stderr" &&
     grep -Fq 'Next steps:' "$hidir/stderr" &&
     grep -Fq 'More help:' "$hidir/stderr"; then
    record help_isolation PASS 0
  else
    printf 'unexpected help_isolation output/record/script\n' >> "$hidir/failure"
    record help_isolation FAIL 0
  fi
fi

# Help and !hints work after a query error and preserve current DB, settings, and session.
cat > "$ARTIFACTS/sql/help_after_error.sql" <<EOF
USE \`$DB\`;
!set outputformat csv
!set timing on
!set nullstring EMPTY
SELECT * FROM no_such_table_help_e2e;
!help
!help sql
!hints
help connect;
SELECT current_database() AS db, CAST(NULL AS STRING) AS n;
!set
EOF
if run_case help_after_error_and_state 1 \
  "hive_cmd --force --no-header -f '$ARTIFACTS/sql/help_after_error.sql'"; then
  haedir="$ARTIFACTS/cases/help_after_error_and_state"
  if grep -Fq "$DB,EMPTY" "$haedir/stdout" &&
     grep -Fq 'Table not found' "$haedir/stderr" &&
     grep -Fq 'Help: sql' "$haedir/stderr" &&
     grep -Fq 'Help: connect' "$haedir/stderr" &&
     grep -Fq 'Next steps:' "$haedir/stderr" &&
     grep -Fq 'outputformat = csv' "$haedir/stderr" &&
     grep -Fq 'timing = true' "$haedir/stderr" &&
     grep -Fq 'nullstring = EMPTY' "$haedir/stderr"; then
    record help_after_error_and_state PASS 1
  else
    printf 'unexpected help_after_error_and_state output\n' >> "$haedir/failure"
    record help_after_error_and_state FAIL 1
  fi
fi

# Interactive REPL first-run onboarding (!hints), marker persistence/permissions,
# -S suppression, unwritable config degradation, history isolation, Tab completion,
# and spell suggestions / help() in REPL.
if command -v python3 >/dev/null 2>&1; then
  cat > "$ARTIFACTS/repl_help_pty.py" <<'PY'
import fcntl, os, pty, select, stat, struct, subprocess, sys, termios, time, unicodedata

bin_path, host, port, user, auth, hist_file, pty_home = sys.argv[1:8]
base_cmd = [
    bin_path, "--no-hiverc", "--color", "never",
    "-u", f"hive2://{host}:{port}/default", "-n", user, "--auth", auth,
]

def config_base_for(home):
    if sys.platform == "darwin":
        return os.path.join(home, "Library", "Application Support")
    return os.path.join(home, ".config")

def marker_path_for(home):
    return os.path.join(config_base_for(home), "hive-go", "seen-hints")

def env_for(home, extra_env=None):
    env = os.environ.copy()
    env["HOME"] = home
    env.pop("XDG_CONFIG_HOME", None)
    if extra_env:
        for k, v in extra_env.items():
            if v is None:
                env.pop(k, None)
            else:
                env[k] = v
    return env

def check_hints_block(text):
    start = text.index("Next steps:")
    lines = text[start:].splitlines()
    # Extract the checklist lines up to the first non-indented line after "Next steps:"
    block = [lines[0]]
    for ln in lines[1:]:
        if ln.startswith("  "):
            block.append(ln)
        else:
            break
    assert 1 < len(block) <= 8, f"hints block line count out of range: {len(block)} {block!r}"
    for idx, ln in enumerate(block, 1):
        w = 0
        for ch in ln:
            cp = ord(ch)
            assert cp >= 0x20 and cp != 0x7F, f"control char in hints line {idx}: {ln!r}"
            w += 2 if unicodedata.east_asian_width(ch) in ("W", "F") else 1
        assert w <= 80, f"hints line {idx} exceeds 80 cols ({w}): {ln!r}"

def run_session(home, extra_args, interactions, extra_env=None):
    master, slave = pty.openpty()
    # Set a real terminal window size so readline enables Tab completion
    # (chzyer/readline disables OnComplete when terminal width == 0).
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
    proc = subprocess.Popen(
        base_cmd + extra_args,
        stdin=slave, stdout=slave, stderr=subprocess.PIPE,
        env=env_for(home, extra_env),
        close_fds=True,
    )
    os.close(slave)
    out_buf = bytearray()
    err_buf = bytearray()

    def drain_until(cond, timeout=15.0):
        deadline = time.time() + timeout
        while time.time() < deadline:
            if cond():
                return True
            rlist = [master]
            if proc.stderr is not None:
                rlist.append(proc.stderr)
            r, _, _ = select.select(rlist, [], [], 0.1)
            if master in r:
                try:
                    chunk = os.read(master, 4096)
                    if chunk:
                        out_buf.extend(chunk)
                except OSError:
                    pass
            if proc.stderr in r:
                chunk = os.read(proc.stderr.fileno(), 4096)
                if chunk:
                    err_buf.extend(chunk)
            if cond():
                return True
            if proc.poll() is not None:
                break
        return cond()

    try:
        if not drain_until(lambda: b"hive-go (" in out_buf):
            raise RuntimeError(f"timed out waiting for initial prompt; out={out_buf!r} err={err_buf!r}")
        for parts, cond in interactions:
            for idx, part in enumerate(parts):
                if idx > 0:
                    time.sleep(0.05)
                os.write(master, part)
            if cond is not None:
                if not drain_until(lambda c=cond: c(out_buf, err_buf)):
                    raise RuntimeError(f"timed out after {parts!r}; out={out_buf!r} err={err_buf!r}")
        proc.wait(timeout=15)
        rem = proc.stderr.read()
        if rem:
            err_buf.extend(rem)
        return proc.returncode, out_buf.decode("utf-8", "replace"), err_buf.decode("utf-8", "replace")
    finally:
        try:
            os.close(master)
        except OSError:
            pass
        if proc.poll() is None:
            proc.kill()
            proc.wait()

os.makedirs(pty_home, exist_ok=True)
marker = marker_path_for(pty_home)

# 1. Non-interactive modes (-e, offline help) must neither show onboarding nor consume state.
r_exec = subprocess.run(base_cmd + ["-e", "SELECT 1"], env=env_for(pty_home), capture_output=True, text=True)
assert r_exec.returncode == 0 and "Next steps:" not in r_exec.stderr
r_help = subprocess.run([bin_path, "help"], env=env_for(pty_home), capture_output=True, text=True)
assert r_help.returncode == 0
assert not os.path.exists(marker), f"non-interactive mode created marker: {marker}"

# 2. -S/--silent REPL suppresses first-run hints and does NOT write marker,
#    while explicit !hints still prints to stderr without writing marker.
code_s, _, err_s = run_session(pty_home, ["-S", "--no-history"], [([b"!quit\n"], None)])
assert code_s == 0, f"silent REPL expected exit 0, got {code_s}"
assert "Next steps:" not in err_s, f"silent REPL printed startup hints: {err_s!r}"
assert not os.path.exists(marker), f"silent REPL created marker: {marker}"

code_sh, _, err_sh = run_session(pty_home, ["-S", "--no-history"], [
    ([b"!hints\n"], lambda o, e: b"Next steps:" in e),
    ([b"!quit\n"], None),
])
assert code_sh == 0
assert "Next steps:" in err_sh
check_hints_block(err_sh)
assert not os.path.exists(marker), f"explicit !hints in -S REPL created marker: {marker}"

# 3. First interactive TTY REPL shows onboarding once, creates 0700 dir + 0600 file,
#    and supports Tab completion (!hin -> !hints, !help conn, help ou), help(), and suggestions.
code, out, err = run_session(pty_home, ["--history-file", hist_file], [
    ([b"!hin\t", b"\n"], lambda o, e: e.count(b"Next steps:") >= 2),
    ([b"!help conn\t", b"\n"], lambda o, e: b"Help: connect" in e and e.count(b"Related:") >= 1),
    ([b"help ou\t", b"\n"], lambda o, e: b"Help: output" in e and e.count(b"Related:") >= 2),
    ([b'help("sql");\n'], lambda o, e: b"Help: sql" in e and e.count(b"Related:") >= 3),
    ([b'help("a","b")\n'], lambda o, e: b'usage: help() or help("<topic>")' in e),
    ([b"!histroy\n"], lambda o, e: b"Did you mean !history?" in e),
    ([b"help zzz\t", b"\x15", b"!help conenct\n"], lambda o, e: b"Did you mean connect?" in e and b"Available topics:" in e),
    ([b"!quit\n"], None),
])
assert code == 0, f"expected exit 0, got {code}: err={err!r}"
assert err.count("Next steps:") == 2, f"expected startup + !hints = 2 checklists, got: {err!r}"
check_hints_block(err)
assert "Help: connect" in err, f"Tab completion for !help failed: err={err!r} out={out!r}"
assert "Help: output" in err, f"Tab completion for help failed: err={err!r} out={out!r}"
assert "Help: sql" in err, f"help(\"sql\") failed: err={err!r}"
assert "Did you mean !history?" in err, f"missing command suggestion: {err!r}"
assert "Did you mean connect?" in err, f"missing topic suggestion: {err!r}"
hist_text = open(hist_file, "r", encoding="utf-8").read() if os.path.exists(hist_file) else ""
assert "Next steps:" not in hist_text, f"startup hints leaked into history: {hist_text!r}"

assert os.path.exists(marker), f"first REPL did not create marker: {marker}"
dir_mode = stat.S_IMODE(os.stat(os.path.dirname(marker)).st_mode)
file_mode = stat.S_IMODE(os.stat(marker).st_mode)
assert dir_mode == 0o700, f"expected marker dir mode 0700, got {oct(dir_mode)}"
assert file_mode == 0o600, f"expected marker file mode 0600, got {oct(file_mode)}"

# 4. Second interactive TTY REPL stays quiet (no onboarding checklist).
code_2, _, err_2 = run_session(pty_home, ["--no-history"], [([b"!quit\n"], None)])
assert code_2 == 0, f"second REPL expected exit 0, got {code_2}"
assert "Next steps:" not in err_2, f"second REPL repeated startup hints: {err_2!r}"

# 5. Deleting the marker file restores first-run onboarding and recreates marker.
os.remove(marker)
code_3, _, err_3 = run_session(pty_home, ["--no-history"], [([b"!quit\n"], None)])
assert code_3 == 0, f"third REPL expected exit 0, got {code_3}"
assert "Next steps:" in err_3, f"deleting marker did not restore hints: {err_3!r}"
assert os.path.exists(marker), f"marker not recreated after deletion: {marker}"
assert stat.S_IMODE(os.stat(marker).st_mode) == 0o600

# 6. Unwritable config location degrades silently to showing hints once without blocking startup.
ro_home = pty_home + "_unwritable"
ro_base = config_base_for(ro_home)
os.makedirs(ro_base, exist_ok=True)
# Create a regular file where the hive-go directory would be so MkdirAll fails even as root.
with open(os.path.join(ro_base, "hive-go"), "w", encoding="utf-8") as f:
    f.write("block")
code_ro, _, err_ro = run_session(ro_home, ["--no-history"], [([b"!quit\n"], None)])
assert code_ro == 0, f"unwritable config blocked startup (exit {code_ro}): {err_ro!r}"
assert "Next steps:" in err_ro, f"unwritable config did not show hints: {err_ro!r}"

# 7. Multi-line SQL is saved as a single collapsed history entry and can be
#    recalled and re-executed with one Up arrow press; aborted input (!reset)
#    is not saved.
ml_hist = hist_file + "_multiline"
if os.path.exists(ml_hist):
    os.remove(ml_hist)
code_ml, out_ml, err_ml = run_session(
    pty_home,
    ["-S", "--output-format", "csv", "--no-header", "--history-file", ml_hist],
    [
        ([b"SELECT\n", b"  -- inline comment\n", b"  100 + 23 AS ml_val;\n"],
         lambda o, e: o.count(b"123") >= 1 and o.rfind(b"hive-go (") > o.rfind(b"123")),
        ([b"\x1b[A", b"\n"],
         lambda o, e: o.count(b"123") >= 2 and o.rfind(b"hive-go (") > o.rfind(b"123")),
        ([b"SELECT\n", b"  'aborted'\n", b"!reset\n"],
         lambda o, e: b"!reset" in o and o.rfind(b"hive-go (") > o.rfind(b"!reset")),
        ([b"!quit\n"], None),
    ],
)
assert code_ml == 0, f"multiline history REPL failed (exit {code_ml}): out={out_ml!r} err={err_ml!r}"
assert out_ml.count("123") == 2, f"expected recalled multi-line SQL to execute twice, got out={out_ml!r}"
ml_lines = [ln for ln in open(ml_hist, "r", encoding="utf-8").read().splitlines() if ln]
assert ml_lines == ["SELECT 100 + 23 AS ml_val;", "!quit"], f"unexpected multiline history: {ml_lines!r}"

# 8. !edit / !e opens the last multi-line SQL (or a file) in $VISUAL/$EDITOR,
#    executes saved edits, updates history, and skips unchanged buffers.
edit_hist = hist_file + "_edit"
if os.path.exists(edit_hist):
    os.remove(edit_hist)
edit_script = os.path.join(pty_home, "fake_editor.sh")
with open(edit_script, "w", encoding="utf-8") as f:
    f.write(
        "#!/bin/sh\n"
        "set -e\n"
        "case \"$(cat \"$1\")\" in\n"
        "  *'100 + 23'*)\n"
        "    grep -q 'SELECT' \"$1\"\n"
        "    test \"$(wc -l < \"$1\")\" -ge 2\n"
        "    printf 'SELECT\\n  100 + 77 AS ml_val;\\n' > \"$1\"\n"
        "    ;;\n"
        "  *'200 + 81'*)\n"
        "    printf 'SELECT 200 + 89 AS file_val;\\n' > \"$1\"\n"
        "    ;;\n"
        "esac\n"
    )
os.chmod(edit_script, 0o700)
edit_file = os.path.join(pty_home, "edit_target.sql")
with open(edit_file, "w", encoding="utf-8") as f:
    f.write("SELECT 200 + 81 AS file_val;\n")

code_ed, out_ed, err_ed = run_session(
    pty_home,
    ["-S", "--output-format", "csv", "--no-header", "--history-file", edit_hist],
    [
        ([b"SELECT\n", b"  100 + 23 AS ml_val;\n"],
         lambda o, e: o.count(b"\n123\r\n") >= 1 and o.rfind(b"hive-go (") > o.rfind(b"\n123\r\n")),
        ([b"!edit\n"],
         lambda o, e: o.count(b"\n177\r\n") >= 1 and o.rfind(b"hive-go (") > o.rfind(b"\n177\r\n")),
        ([b"\x1b[A", b"\n"],
         lambda o, e: o.count(b"\n177\r\n") >= 2 and o.rfind(b"hive-go (") > o.rfind(b"\n177\r\n")),
        ([f"!e {edit_file}\n".encode("utf-8")],
         lambda o, e: o.count(b"\n289\r\n") >= 1 and o.rfind(b"hive-go (") > o.rfind(b"\n289\r\n")),
        ([b"!quit\n"], None),
    ],
    extra_env={"VISUAL": edit_script, "EDITOR": None},
)
assert code_ed == 0, f"!edit REPL failed (exit {code_ed}): out={out_ed!r} err={err_ed!r}"
assert out_ed.count("\n177\r\n") == 2, f"expected !edit query + Up recall to output 177 twice: {out_ed!r}"
assert out_ed.count("\n289\r\n") == 1, f"expected !e <file> to output 289 once: {out_ed!r}"
assert "200 + 89" in open(edit_file, "r", encoding="utf-8").read(), "edited file was not preserved"
ed_lines = [ln for ln in open(edit_hist, "r", encoding="utf-8").read().splitlines() if ln]
assert "SELECT 100 + 77 AS ml_val;" in ed_lines, f"edited SQL missing from history: {ed_lines!r}"

code_noop, out_noop, err_noop = run_session(
    pty_home,
    ["--output-format", "csv", "--no-header", "--no-history"],
    [
        ([b"SELECT 50 + 5;\n"],
         lambda o, e: o.count(b"\n55\r\n") >= 1 and o.rfind(b"hive-go (") > o.rfind(b"\n55\r\n")),
        ([b"!e\n"],
         lambda o, e: b"Edit unchanged; not executed" in e and o.rfind(b"hive-go (") > o.rfind(b"!e")),
        ([b"!quit\n"], None),
    ],
    extra_env={"VISUAL": "true", "EDITOR": None},
)
assert code_noop == 0, f"!e unchanged check failed (exit {code_noop}): out={out_noop!r} err={err_noop!r}"
assert out_noop.count("\n55\r\n") == 1, f"unchanged !e should not re-execute query: {out_noop!r}"
PY
  if run_case help_repl_pty 0 \
    "python3 '$ARTIFACTS/repl_help_pty.py' '$BIN' '$HOST' '$PORT' '$USER' '$AUTH' '$ARTIFACTS/repl_pty_history' '$ARTIFACTS/pty-home'"; then
    record help_repl_pty PASS 0
  fi
else
  record help_repl_pty SKIP 0
fi

# Shim compatibility subcommand (install, status, conflict guard, uninstall).
SHIM_DIR="$ARTIFACTS/shim-bin"
if run_case shim_lifecycle 0 \
  "'$BIN' shim install --dir '$SHIM_DIR' && '$BIN' shim status --dir '$SHIM_DIR' && '$SHIM_DIR/hive' --version && '$BIN' shim uninstall --dir '$SHIM_DIR'"; then
  sdir="$ARTIFACTS/cases/shim_lifecycle"
  if grep -q 'installed shim:' "$sdir/stdout" &&
     grep -q '(installed)' "$sdir/stdout" &&
     grep -q '^hive-go ' "$sdir/stdout" &&
     grep -q 'removed shim:' "$sdir/stdout" &&
     [ ! -e "$SHIM_DIR/hive" ]; then
    record shim_lifecycle PASS 0
  else
    printf 'unexpected shim_lifecycle output\n' >> "$sdir/failure"
    record shim_lifecycle FAIL 0
  fi
fi

# ---------------------------------------------------------------- done

if [ "$FAIL" -ne 0 ]; then
  echo "E2E FAILED: PASS=$PASS FAIL=$FAIL SKIP=$SKIP" >&2
  echo "artifacts: $ARTIFACTS" >&2
  exit 1
fi
echo "E2E PASSED: PASS=$PASS FAIL=$FAIL SKIP=$SKIP"
echo "artifacts: $ARTIFACTS"
exit 0
