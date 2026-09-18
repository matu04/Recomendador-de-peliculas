package recommendations

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// Las claves de producción no deben cambiar nunca por accidente: un worker y
// una API desplegados con nombres distintos dejarían de verse.
func TestNewRedisQueue_UsesTheProductionKeys(t *testing.T) {
	if pendingKey != "recommendations:pending" || processingKey != "recommendations:processing" {
		t.Fatalf("las constantes de producción cambiaron: %q / %q", pendingKey, processingKey)
	}

	q := NewRedisQueue(nil)
	if q.pendingKey != "recommendations:pending" || q.processingKey != "recommendations:processing" {
		t.Fatalf("NewRedisQueue debe usar las claves de producción, usa %q / %q", q.pendingKey, q.processingKey)
	}
}

// newRedisQueueWithKeys (solo para tests) usa exactamente las claves dadas.
func TestNewRedisQueueWithKeys_UsesTheGivenKeys(t *testing.T) {
	q := newRedisQueueWithKeys(nil, "test:x:pending", "test:x:processing")
	if q.pendingKey != "test:x:pending" || q.processingKey != "test:x:processing" {
		t.Fatalf("claves inesperadas: %q / %q", q.pendingKey, q.processingKey)
	}
}

// Los tests de integración usan claves exclusivas (newRedisQueueWithKeys) y NO
// deben poder tocar jamás las de producción. Por eso ningún método de
// RedisQueue puede referirse a las constantes pendingKey/processingKey
// directamente: todos deben usar las claves de la instancia (q.pendingKey,
// q.processingKey). Este chequeo estático corre sin Redis, así que protege
// incluso cuando los tests de integración no se pueden ejecutar.
func TestRedisQueueMethods_NeverUseTheProductionKeyConstantsDirectly(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "queue.go", nil, 0)
	if err != nil {
		t.Fatalf("no se pudo analizar queue.go: %v", err)
	}

	checked := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Body == nil || !receiverIsRedisQueue(fn) {
			continue
		}
		checked++

		// Los identificadores que aparecen como campo (q.pendingKey) son válidos.
		fieldSelectors := map[*ast.Ident]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				fieldSelectors[sel.Sel] = true
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && !fieldSelectors[id] && (id.Name == "pendingKey" || id.Name == "processingKey") {
				t.Errorf("%s usa la constante %s directamente (%s): debe usar la clave de la instancia",
					fn.Name.Name, id.Name, fset.Position(id.Pos()))
			}
			return true
		})
	}
	if checked < 5 {
		t.Fatalf("se esperaba revisar al menos los 5 métodos de RedisQueue, se revisaron %d", checked)
	}
}

func receiverIsRedisQueue(fn *ast.FuncDecl) bool {
	if len(fn.Recv.List) != 1 {
		return false
	}
	star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && id.Name == "RedisQueue"
}
