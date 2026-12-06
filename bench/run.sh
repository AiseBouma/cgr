#!/bin/sh
# Usage: bench/run.sh [path-to-cgrc] [live] [churn]
# Fills in the templates bench/*.cgr (LIVE, CHURN, REPS=CHURN/1000), compiles them and measures the running time.
CGRC=${1:-./cgrc}
LIVE=${2:-20000}
CHURN=${3:-20000}
REPS=$((CHURN / 1000))
DIR=$(mktemp -d)
for s in a b d t; do
	sed "s/LIVE/$LIVE/g; s/CHURN/$CHURN/g; s/REPS/$REPS/g" "$(dirname "$0")/$s.cgr" > $DIR/$s.cgr
	$CGRC -o $DIR/$s $DIR/$s.cgr || exit 1
	START=$(date +%s.%N)
	CGR_TRACE=1 $DIR/$s > /dev/null 2> $DIR/$s.err
	END=$(date +%s.%N)
	printf "scenario %s  live=%s churn=%s  %7.3f s   %s\n" $s $LIVE $CHURN $(echo "$END - $START" | bc) "$(tail -1 $DIR/$s.err)"
done
rm -rf $DIR
