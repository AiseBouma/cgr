#!/bin/sh
# Compares two versions of the cgr compiler (and Go) by running them ALTERNATELY, so that fluctuations of the
# machine affect both sides equally. Usage: bench/ab.sh <cgrc-old> <cgrc-new> [runs] [programs...]
# (from the project directory; every program is in bench/vsgo/progs/<name>/)
OLD=$1; NEW=$2; RUNS=${3:-9}; shift 3 2>/dev/null
PROGS=${*:-"fib sieve collatz list bst churn linkstore hub"}
DIR=$(mktemp -d)
ms() { S=$(date +%s%N); "$@" >/dev/null 2>&1; E=$(date +%s%N); echo $(( (E-S)/1000000 )); }
med() { sort -n | sed -n "$(( ($1+1)/2 ))p"; }
printf "%-10s %9s %9s %9s   %s\n" program "old" "new" "Go" "new vs old"
for p in $PROGS; do
	cp bench/vsgo/progs/$p/$p.cgr $DIR/$p.cgr
	$OLD -o $DIR/$p.old $DIR/$p.cgr || exit 1
	$NEW -o $DIR/$p.new $DIR/$p.cgr || exit 1
	go build -o $DIR/$p.go ./bench/vsgo/progs/$p || exit 1
	: > $DIR/a; : > $DIR/b; : > $DIR/g
	i=0
	while [ $i -lt $RUNS ]; do
		ms $DIR/$p.old >> $DIR/a; ms $DIR/$p.new >> $DIR/b; ms $DIR/$p.go >> $DIR/g
		i=$((i+1))
	done
	a=$(med $RUNS < $DIR/a); b=$(med $RUNS < $DIR/b); g=$(med $RUNS < $DIR/g)
	printf "%-10s %6s ms %6s ms %6s ms   %+d%%\n" $p $a $b $g $(( (b-a)*100/a ))
done
rm -rf $DIR
