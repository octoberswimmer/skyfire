package js_parser

// This file converts the TypeScript parts of esbuild's AST, and the
// TypeScript information that the ESTree parse mode records, to
// typescript-estree nodes.

import (
	"github.com/octoberswimmer/skyfire/estree/ast"
	"github.com/octoberswimmer/skyfire/internal/js_ast"
)

func (est *estreeState) exprTypeArgs(e js_ast.E) ast.Node {
	if est.typeArgs == nil {
		return nil
	}
	return est.typeArgs[e]
}

// attachExprTS sets the type annotation of an identifier expression that
// is used as an arrow function parameter.
func (c *estConv) attachExprTS(n *ast.Identifier, e js_ast.Expr) {
	if info := c.est.exprTSOf(e); info != nil {
		n.TypeAnnotation = info.typeAnnotation
		n.Optional = info.optional
	}
}

func (c *estConv) withExprTS(e js_ast.Expr, r estRange) estRange {
	if info := c.est.exprTSOf(e); info != nil && info.end > r.end {
		r.end = info.end
	}
	return r
}

// attachBindingTS sets the type annotation and optional flag of a binding
// and returns its range extended to cover them.
func (c *estConv) attachBindingTS(n ast.Node, b js_ast.Binding, r estRange) estRange {
	info := c.est.bindingTS[b.Data]
	if info == nil {
		return r
	}
	switch n := n.(type) {
	case *ast.Identifier:
		n.TypeAnnotation = info.typeAnnotation
		n.Optional = info.optional
	case *ast.ArrayPattern:
		n.TypeAnnotation = info.typeAnnotation
		n.Optional = info.optional
	case *ast.ObjectPattern:
		n.TypeAnnotation = info.typeAnnotation
		n.Optional = info.optional
	}
	if info.end > r.end {
		r.end = info.end
	}
	return r
}

// moveTypeAnnotationToRest moves the type annotation of a rest parameter's
// argument to the RestElement, as typescript-estree does.
func (c *estConv) moveTypeAnnotationToRest(rest *ast.RestElement, value ast.Node) {
	var ta *ast.Node
	switch v := value.(type) {
	case *ast.Identifier:
		ta = &v.TypeAnnotation
	case *ast.ArrayPattern:
		ta = &v.TypeAnnotation
	case *ast.ObjectPattern:
		ta = &v.TypeAnnotation
	}
	if ta == nil || *ta == nil {
		return
	}
	rest.TypeAnnotation = *ta
	*ta = nil
	if id, ok := value.(*ast.Identifier); ok {
		start := c.est.byteStart(id)
		name, end := c.identAt(start)
		_ = name
		c.set(id, start, end)
	}
}

// wrapParam adds decorators to a parameter and wraps a parameter property
// such as "private x" in a TSParameterProperty.
func (c *estConv) wrapParam(arg js_ast.Arg, n ast.Node, start int32, end int32) ast.Node {
	info := c.est.bindingTS[arg.Binding.Data]
	decorators := c.decorators(arg.Decorators)
	if info != nil && info.paramProp {
		pp := &ast.TSParameterProperty{Parameter: n, Accessibility: info.accessibility, Readonly: info.readonly, Override: info.override, Decorators: decorators}
		ppStart := info.paramStart
		if len(arg.Decorators) > 0 && arg.Decorators[0].AtLoc.Start < ppStart {
			ppStart = arg.Decorators[0].AtLoc.Start
		}
		return c.set(pp, ppStart, end)
	}
	if len(decorators) > 0 {
		switch v := n.(type) {
		case *ast.Identifier:
			v.Decorators = decorators
		case *ast.ArrayPattern:
			v.Decorators = decorators
		case *ast.ObjectPattern:
			v.Decorators = decorators
		case *ast.AssignmentPattern:
			v.Decorators = decorators
		case *ast.RestElement:
			v.Decorators = decorators
		}
	}
	return n
}

func (c *estConv) tsExpr(e js_ast.Expr, d *js_ast.ETSExpr, r estRange, inChain bool) ast.Node {
	typ, _ := d.Type.(ast.Node)
	switch d.Kind {
	case js_ast.TSExprAs:
		return c.setR(&ast.TSAsExpression{Expression: c.expr(d.Value), TypeAnnotation: typ}, r)
	case js_ast.TSExprSatisfies:
		return c.setR(&ast.TSSatisfiesExpression{Expression: c.expr(d.Value), TypeAnnotation: typ}, r)
	case js_ast.TSExprNonNull:
		return c.setR(&ast.TSNonNullExpression{Expression: c.exprIn(d.Value, inChain && !c.isParenthesized(d.Value))}, r)
	case js_ast.TSExprTypeAssertion:
		return c.setR(&ast.TSTypeAssertion{Expression: c.expr(d.Value), TypeAnnotation: typ}, r)
	case js_ast.TSExprInstantiation:
		return c.setR(&ast.TSInstantiationExpression{Expression: c.expr(d.Value), TypeArguments: typ}, r)
	}
	return c.expr(d.Value)
}

func (c *estConv) enumDecl(s js_ast.Stmt, d *js_ast.SEnum) ast.Node {
	if n, ok := c.est.enums[d]; ok {
		return n
	}
	return nil
}

func (c *estConv) namespaceDecl(s js_ast.Stmt, d *js_ast.SNamespace) ast.Node {
	if n, ok := c.est.namespaces[d]; ok {
		return n
	}
	return nil
}
