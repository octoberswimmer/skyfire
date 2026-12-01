x = {
	#a: 1,
	#b() {},
	#c?<T>() {},
	#d!() {},
	get #e() { return 1; },
	set #e(v) {},
	async #f() {},
	*#g() {},
	async *#h() {},
	#constructor() {},
};
({ #i: j, #k() {} } = l);
let { #m: n } = o;
function p({ #q: [r] = [] }) {}
class C { #s; m() { return { #s() {} }; } }
