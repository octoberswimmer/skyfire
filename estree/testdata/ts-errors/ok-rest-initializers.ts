let { ...a = 1 } = b;
let [...c = 2] = d;
function f({ ...e = 3 }, [...g = 4]) {}
const h = ({ ...i = 5 }) => i;
const j = ([...k = 6]) => k;
let { ...l: m } = n;
let { ...o: [p] = [] } = q;
let { ...r: s = 7, t } = u;
