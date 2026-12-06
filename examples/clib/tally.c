#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "tally.h"

struct tally {
    char *name;
    long count;
    double sum, min, max;
};

tally *tally_new(const char *name) {
    if (!*name) return NULL;
    tally *t = calloc(1, sizeof *t);
    t->name = strdup(name);
    return t;
}

void tally_add(tally *t, double x) {
    if (t->count == 0 || x < t->min) t->min = x;
    if (t->count == 0 || x > t->max) t->max = x;
    t->count++;
    t->sum += x;
}

long tally_count(const tally *t) { return t->count; }
double tally_mean(const tally *t) { return t->count ? t->sum / t->count : 0; }
const char *tally_name(const tally *t) { return t->name; }

char *tally_report(const tally *t) {
    char *s = malloc(200);
    snprintf(s, 200, "%s: %ld values from %g to %g", t->name, t->count, t->min, t->max);
    return s;
}

void tally_free(tally *t) {
    free(t->name);
    free(t);
}

long checksum(const unsigned char *data, long n) {
    long sum = 0;
    for (long i = 0; i < n; i++) sum = (sum * 31 + data[i]) % 1000003;
    return sum;
}
