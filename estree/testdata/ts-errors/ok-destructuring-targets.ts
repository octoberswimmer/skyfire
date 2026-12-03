({ a: b, c: d.e, f: g[0], h: (i), j: k!, l: m as any, n: { o }, p: [q], r: s = 1, ...t } = x);
[a, , b.c, d[0], (e), f!, [g], { h }, i = 1, ...j] = x;
[...[k]] = x;
({ ...l.m } = x);
for ({ a: b } of x);
for ([c] in x);
x = { get a() { return 1; }, set a(v) {}, b() {} };
