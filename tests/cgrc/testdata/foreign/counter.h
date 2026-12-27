#ifndef COUNTER_H
#define COUNTER_H
typedef struct counter counter;
counter *counter_new(const char *name);
void counter_add(counter *c, long n);
long counter_get(counter *c);
const char *counter_name(counter *c);
char *counter_describe(counter *c);
void counter_free(counter *c);
long counter_freed(void);
long sum_bytes(const unsigned char *p, long n);
void fill(unsigned char *p, long n);
double half(double x);
int is_even(long n);
#endif
