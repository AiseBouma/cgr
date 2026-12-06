/* A small C library: a tally of numbers (count, sum, minimum, maximum), used by main.cgr. */
#ifndef TALLY_H
#define TALLY_H

typedef struct tally tally;

tally *tally_new(const char *name); /* NULL if the name is empty */
void tally_add(tally *t, double x);
long tally_count(const tally *t);
double tally_mean(const tally *t);
const char *tally_name(const tally *t);
char *tally_report(const tally *t); /* a new string: release it with free() */
void tally_free(tally *t);
long checksum(const unsigned char *data, long n);

#endif
