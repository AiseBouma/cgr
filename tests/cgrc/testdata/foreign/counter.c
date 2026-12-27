#include <stdlib.h>
#include <string.h>
#include <stdio.h>
#include "counter.h"
struct counter { char *name; long n; };
static long nfreed = 0;
counter *counter_new(const char *name) {
    if (!*name) return NULL;
    counter *c = malloc(sizeof *c); c->name = strdup(name); c->n = 0; return c;
}
void counter_add(counter *c, long n) { c->n += n; }
long counter_get(counter *c) { return c->n; }
const char *counter_name(counter *c) { return c->name; }
char *counter_describe(counter *c) { char *b = malloc(100); snprintf(b, 100, "%s=%ld", c->name, c->n); return b; }
void counter_free(counter *c) { free(c->name); free(c); nfreed++; }
long counter_freed(void) { return nfreed; }
long sum_bytes(const unsigned char *p, long n) { long s = 0; for (long i = 0; i < n; i++) s += p[i]; return s; }
void fill(unsigned char *p, long n) { for (long i = 0; i < n; i++) p[i] = (unsigned char)(i + 1); }
double half(double x) { return x / 2; }
int is_even(long n) { return n % 2 == 0; }
