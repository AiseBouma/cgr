/* Fuzz test for the runtime: random operations on a small graph. Roots are on the shadow stack
 * (fixed "slots" plus local variables that are pushed and popped); cleanup is deferred and
 * only happens at a flush, at random moments (also in the middle of a function return). After every flush
 * we compare with a naive reachability oracle and check the invariants:
 *   - exactly the objects reachable from the roots are alive;
 *   - every reachable object without support is a root itself;
 *   - a support has a lower level and is still a parent; the hash index is correct.
 * Besides structs (N) the graph contains arrays of references (type number 2): append, overwriting and
 * reading elements. The same object can be in an array several times (duplicate parent entries: a chain in the hash index).
 * Meant to run under AddressSanitizer.
 *   cc -g -fsanitize=address,undefined -fno-strict-aliasing -o fuzz tests/runtime_fuzz.c && ./fuzz [seeds] [steps] */
#include "../internal/codegen/runtime.h"

typedef struct N N;
struct N { cgr_header h; N *f_a; N *f_b; };
static const uint32_t N_offs[] = { offsetof(N, f_a), offsetof(N, f_b) };
static const cgr_type N_type = { "N", 2, N_offs };
static const cgr_type A_type = { "[]N", 0, NULL, sizeof(void *), CGR_ARR_REFS };
static const cgr_type *const N_table[] = { &cgr_bytes_type, &N_type, &A_type };
static N *N_new(void) { return (N *)cgr_alloc(sizeof(N), 1); }
/* The slots are declared as N *, but can also hold an array; look at the type number. */
#define IS_N(x) ((x) && (x)->h.tid == 1)
#define IS_A(x) ((x) && (x)->h.tid == 2)
#define AR(x) ((cgr_arr *)(x))

#ifndef NSLOT
#define NSLOT 6
#endif
#define NLOCAL 32
static N *slots[NSLOT];
static N *locals[NLOCAL];
static size_t local_sp[NLOCAL];
static int nlocals;
static const cgr_vardesc vd_slot = { "slot", CGR_V_LOCAL, 1 };
static const cgr_vardesc vd_local = { "lokaal", CGR_V_LOCAL, 2 };

static N *cur_temp;   /* a temporary that can be the only root of its object at this moment */
static N *all[200000];
static int nall;

static uint64_t rng_state;
static uint32_t rnd(void) {
    rng_state = rng_state * 6364136223846793005ULL + 1442695040888963407ULL;
    return (uint32_t)(rng_state >> 33);
}

static long idx_seen = 0;   /* how often a reachable object had a hash index */
static int mark_epoch;
static int marks[200000];
static int idx_of(N *n) {
    for (int i = nall - 1; i >= 0; i--) if (all[i] == n) return i;
    return -1;
}
static int reach_count;
static void reach(N *n) {
    if (!n) return;
    int i = idx_of(n);
    if (i < 0) { fprintf(stderr, "ERROR: reference to a freed object\n"); exit(1); }
    if (marks[i] == mark_epoch) return;
    marks[i] = mark_epoch;
    reach_count++;
    if (IS_A(n)) {
        for (int64_t k = 0; k < AR(n)->len; k++) reach(((N **)AR(n)->data)[k]);
        return;
    }
    reach(n->f_a);
    reach(n->f_b);
}

static int is_direct_root(N *n) {
    for (int i = 0; i < NSLOT; i++) if (slots[i] == n) return 1;
    for (int i = 0; i < nlocals; i++) if (locals[i] == n) return 1;
    return (void *)n == cgr_retreg || n == cur_temp;
}

static void check(void) {
    mark_epoch++;
    reach_count = 0;
    for (int i = 0; i < NSLOT; i++) reach(slots[i]);
    for (int i = 0; i < nlocals; i++) reach(locals[i]);
    reach((N *)cgr_retreg);
    reach(cur_temp);
    if ((int64_t)(cgr_allocs - cgr_frees) != reach_count) {
        fprintf(stderr, "ERROR: %lld objects alive, but %d reachable\n",
                (long long)(cgr_allocs - cgr_frees), reach_count);
        for (int i = 0; i < nall; i++) if (marks[i] != mark_epoch) {
            cgr_header *h = &all[i]->h;
            fprintf(stderr, "  unreachable but alive: %p  sup=%p queued=%d pend=%d dead=%d nparents=%u rmark=%u epoch=%u level=%llu\n",
                    (void *)h, (void *)h->sup, h->queued, h->pend, h->dead, h->nparents, h->rmark, cgr_epoch, (unsigned long long)h->level);
            cgr_pref *pa = cgr_parr(h);
            for (uint32_t k = 0; k < h->nparents; k++) fprintf(stderr, "     parent %p\n", (void *)CGR_PREF_OWNER(pa[k]));
            if (h->sup) { cgr_header *p = h->sup; fprintf(stderr, "     sup: queued=%d pend=%d nparents=%u sup=%p rmark==epoch:%d\n", p->queued, p->pend, p->nparents, (void *)p->sup, p->rmark == cgr_epoch); }
        }
        exit(1);
    }
    for (int i = 0; i < nall; i++) {
        if (marks[i] != mark_epoch) continue;
        cgr_header *h = &all[i]->h;
        if (h->pend || h->dead || h->queued) { fprintf(stderr, "ERROR: pending/dead/queued object after flush\n"); exit(1); }
        if (h->cparents >= CGR_IDX_MIN) {   /* the hash index must describe exactly the parents array */
            idx_seen++;
            uint32_t *ix = *cgr_idxp(h), *nx = cgr_idx_next(h), *pv = cgr_idx_prev(h), heads = 0;
            for (uint32_t k = 0; k < h->nparents; k++) {
                /* the chain of every position leads to the first position of its value, which the table finds */
                cgr_pref e = h->parents.ptr[k];
                if (nx[k] && (nx[k] > h->nparents || pv[nx[k] - 1] != k + 1 || h->parents.ptr[nx[k] - 1] != e)) {
                    fprintf(stderr, "ERROR: hash index is wrong (next of %u)\n", k); exit(1);
                }
                if (pv[k] && (pv[k] > h->nparents || nx[pv[k] - 1] != k + 1 || h->parents.ptr[pv[k] - 1] != e)) {
                    fprintf(stderr, "ERROR: hash index is wrong (previous of %u)\n", k); exit(1);
                }
                uint32_t hd = k, steps = 0;
                while (pv[hd] && steps++ <= h->nparents) hd = pv[hd] - 1;
                if (pv[k] == 0) heads++;
                uint32_t t = cgr_idx_find(h, e);
                if (pv[hd] || t == UINT32_MAX || ix[t] != hd + 1) { fprintf(stderr, "ERROR: hash index is wrong (%u)\n", k); exit(1); }
            }
            uint32_t used = 0;
            for (uint32_t t = 0; t < (1u << (h->cparents + 1)); t++) if (ix[t]) used++;
            if (used != heads) { fprintf(stderr, "ERROR: hash index has %u entries for %u values\n", used, heads); exit(1); }
            for (uint32_t k = h->nparents; k < (1u << h->cparents); k++)
                if (nx[k] || pv[k]) { fprintf(stderr, "ERROR: hash index: position %u after the last has a chain\n", k); exit(1); }
        }
        if (!h->sup && !is_direct_root(all[i])) { fprintf(stderr, "ERROR: object without support and without root\n"); exit(1); }
        if (h->sup) {
            cgr_header *p = h->sup;
            if (!(p->level < h->level)) { fprintf(stderr, "ERROR: level of support not lower\n"); exit(1); }
            int ok = 0;
            cgr_pref *pa = cgr_parr(h);
            for (uint32_t k = 0; k < h->nparents; k++) if (CGR_PREF_OWNER(pa[k]) == p) ok = 1;
            if (!ok) { fprintf(stderr, "ERROR: support is no longer a parent\n"); exit(1); }
        }
    }
    int w = 0;   /* compact all[] (remove freed objects) */
    for (int i = 0; i < nall; i++) if (marks[i] == mark_epoch) { all[w] = all[i]; marks[w] = mark_epoch; w++; }
    nall = w;
}

/* On an error: print the seed and the last operations, so a failing case can be reproduced. */
static struct { int op, i, j; int flush; } tr[1 << 16];
static int ntr, trace_ok = 0;
static uint64_t cur_seed;
static void print_trace(void) {
    if (trace_ok) return;
    fprintf(stderr, "seed %llu, %d stappen; laatste bewerkingen:\n", (unsigned long long)cur_seed, ntr);
    for (int k = ntr > 25 ? ntr - 25 : 0; k < ntr; k++)
        fprintf(stderr, "  %3d: %s op=%d i=%d j=%d\n", k, tr[k].flush ? "FLUSH" : "     ", tr[k].op, tr[k].i, tr[k].j);
}
static void flush_check(void) {
    if (ntr < (1 << 16)) { tr[ntr].op = -1; tr[ntr].flush = 1; ntr++; }
    cgr_flush(); check();
}

static void new_in_slot(int i) {
    N *t = N_new();
    all[nall++] = t;
    size_t sp0 = cgr_sp;
    CGR_PUSH(t, &cgr_vd_temp);       /* like codegen: first into a rooted temporary */
    CGR_SET(slots[i], t);
    CGR_POPTO(sp0);
}

static long arr_appends = 0, arr_dups = 0;

static void new_array_in_slot(int i) {
    N *t = (N *)cgr_arr_new(2, 0, (int64_t)(rnd() % 3), 0);
    all[nall++] = t;
    size_t sp0 = cgr_sp;
    CGR_PUSH(t, &cgr_vd_temp);
    CGR_SET(slots[i], t);
    CGR_POPTO(sp0);
}

static void run(uint64_t seed, int steps) {
    rng_state = seed * 2654435761u + 1;
    cur_seed = seed; ntr = 0;
    nlocals = 0;
    for (int k = 0; k < NSLOT; k++) CGR_PUSH(slots[k], &vd_slot);
#ifdef HUBBIAS
    for (int k = 0; k < NSLOT; k++) new_in_slot(k);   /* fill all slots in advance; slot 0 is the hub */
    flush_check();
#endif
    for (int s = 0; s < steps; s++) {
        int i = (int)(rnd() % NSLOT), j = (int)(rnd() % NSLOT);
        unsigned op = rnd() % 18;
#ifdef HUBBIAS
        /* Slot 0 keeps its object (the "hub"); all other slots often point to it. That way the hub gets
           dozens of parents that disappear in random order: that is what the hash index must handle. */
        i = 1 + (int)(rnd() % (NSLOT - 1));
        if (rnd() % 3) j = 0;
        op = rnd() % 20;                 /* many field and element assignments, few new objects */
        if (op >= 18) op = 4 + (op & 1);
        if (op == 0 || op == 1) { if (rnd() % 4) op = 4; }
        if (op == 13 && rnd() % 2) op = 14;   /* often put the hub in an array: duplicate entries */
#ifdef ARRHUB
        /* Mostly arrays: the hub ends up dozens of times in the same arrays (duplicate entries in its hash index),
           and elements are overwritten in random order, so those entries disappear in mixed order. */
        { unsigned r = rnd() % 100;
          op = r < 8 ? 13 : r < 55 ? 14 : r < 92 ? 16 : r < 96 ? 17 : 4; }
#endif
#endif
        if (ntr < (1 << 16)) { tr[ntr].op = (int)op; tr[ntr].i = i; tr[ntr].j = j; tr[ntr].flush = 0; ntr++; }
        switch (op) {
        case 0: case 1: new_in_slot(i); break;
        case 2: CGR_SET(slots[i], slots[j]); break;
        case 3: CGR_SET(slots[i], (N *)NULL); break;
        case 4: if (IS_N(slots[i])) CGR_FSTORE(slots[i], f_a, 0, slots[j]); break;
        case 5: if (IS_N(slots[i])) CGR_FSTORE(slots[i], f_b, 1, slots[j]); break;
        case 6: if (IS_N(slots[i])) CGR_FSTORE(slots[i], f_a, 0, (N *)NULL); break;
        case 7: if (IS_N(slots[i]) && slots[i]->f_b) { N *x = slots[i]->f_b; CGR_SET(slots[j], x); } break;
        case 13: new_array_in_slot(i); break;
        case 14: case 15: /* append(a, x), sometimes the same x several times; or a.append(b) with a whole array (also a.append(a)) */
            if (IS_A(slots[i]) && IS_A(slots[j]) && AR(slots[j])->len <= 8 && AR(slots[i])->len < 64 && rnd() % 2) {   /* keep it small: a.append(a) doubles */
                CGR_APPEND_ALL(slots[i], slots[j], true);
                arr_appends += AR(slots[j])->len;
            } else if (IS_A(slots[i])) {
                int n = 1 + (int)(rnd() % 3);
                for (int k = 0; k < n; k++) CGR_APPEND_REF(N *, slots[i], slots[j]);
                arr_appends += n;
                if (n > 1 && slots[j]) arr_dups++;
            }
            break;
        case 16: /* a[k] = x */
            if (IS_A(slots[i]) && AR(slots[i])->len > 0) {
                int64_t k = (int64_t)(rnd() % (uint32_t)AR(slots[i])->len);
                if (rnd() % 4 == 0) CGR_ESTORE(N *, slots[i], k, 0, (N *)NULL, cgr_ext);
                else CGR_ESTORE(N *, slots[i], k, 0, slots[j], cgr_ext);
            } else if (IS_A(slots[i])) { /* a[k] = x past the end: the array is extended (NULL in between) */
                int64_t k = AR(slots[i])->len + (int64_t)(rnd() % 3);
                CGR_ESTORE(N *, slots[i], k, 0, slots[j], cgr_ext);
            }
            break;
        case 17: /* x = a[k] */
            if (IS_A(slots[i]) && AR(slots[i])->len > 0) {
                int64_t k = (int64_t)(rnd() % (uint32_t)AR(slots[i])->len);
                N *x = CGR_EL(N *, slots[i], k, 0);
                CGR_SET(slots[j], x);
            }
            break;
        case 8: { /* function that returns an object: return register, callee cleans up, caller takes over */
            N *x = slots[j];
            cgr_ret_set(x);
            CGR_SET(slots[j], (N *)NULL);   /* the callee releases its variable */
            if (rnd() & 1) flush_check();    /* a flush before the caller has taken over the object */
            N *t = x;
            size_t sp0 = cgr_sp;
            CGR_PUSH(t, &cgr_vd_temp);
            cgr_ret_clear();
            CGR_SET(slots[i], t);
            CGR_POPTO(sp0);
            break; }
        case 9: /* new local variable (scope opens) */
            if (nlocals < NLOCAL) {
                locals[nlocals] = slots[j];
                local_sp[nlocals] = cgr_sp;
                CGR_PUSH(locals[nlocals], &vd_local);
                nlocals++;
            }
            break;
        case 10: /* scope closes: the local variable disappears */
            if (nlocals > 0) {
                nlocals--;
                cgr_popto(local_sp[nlocals]);
                locals[nlocals] = NULL;
            }
            break;
        case 12: { /* discarded result: an object held ONLY by its temporary (like a function
   result that is not stored). A flush in between must not free it; after the cut-off it must die. */
            N *t = N_new();
            all[nall++] = t;
            size_t sp0 = cgr_sp;
            CGR_PUSH(t, &cgr_vd_temp);
            cur_temp = t;
            if (rnd() & 1) flush_check();
            CGR_POPTO(sp0);
            cur_temp = NULL;
            break; }
        case 11: if (nlocals > 0) { int k = (int)(rnd() % nlocals); CGR_SET(locals[k], slots[j]); } break;   /* index first: the macro evaluates its argument several times */
        }
        if (rnd() % 4 == 0) flush_check();   /* deferral is the rule: operations remain unprocessed in between */
    }
    while (nlocals > 0) { nlocals--; cgr_popto(local_sp[nlocals]); locals[nlocals] = NULL; }
    for (int k = 0; k < NSLOT; k++) CGR_SET(slots[k], (N *)NULL);
    cgr_popto(0);
    cgr_flush();
    check();
    if (cgr_allocs != cgr_frees) { fprintf(stderr, "ERROR: leak at the end\n"); exit(1); }
}

int main(int argc, char **argv) {
    atexit(print_trace);
    cgr_types = N_table;
    if (getenv("CGR_FASTFREE")) cgr_fastfree = atoi(getenv("CGR_FASTFREE"));   /* 0 = fast path disabled */
    int seeds = argc > 1 ? atoi(argv[1]) : 200;
    int steps = argc > 2 ? atoi(argv[2]) : 400;
    if (argc > 3) { run((uint64_t)atoi(argv[3]), steps); printf("ok\n"); return 0; }   /* single_seed */
    for (int s = 1; s <= seeds; s++) run((uint64_t)s, steps);
#ifdef HUBBIAS
    if (idx_seen == 0) { trace_ok = 1; fprintf(stderr, "ERROR: the hash index was never used in this test\n"); return 1; }
#endif
#ifndef HUBBIAS   /* in the hub configuration objects exist almost only through fields: the fast path does not apply there */
    if (cgr_fastfree && cgr_fastfrees == 0) { trace_ok = 1; fprintf(stderr, "ERROR: the fast path (direct freeing) was never used\n"); return 1; }
#endif
    trace_ok = 1;
    if (arr_appends == 0 || arr_dups == 0) { trace_ok = 1; fprintf(stderr, "ERROR: arrays (with duplicate elements) were never used\n"); return 1; }
    printf("ok: %d seeds x %d steps (hash index in %ld checks, %lld objects freed directly, %ld appends)\n", seeds, steps, idx_seen, (long long)cgr_fastfrees, arr_appends);
    return 0;
}
