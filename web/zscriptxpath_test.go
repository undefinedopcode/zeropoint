//go:build !sobek

package web

import "testing"

// document.evaluate and XPathEvaluator, as Chrome's (results, their
// types, and the errors Blink's bindings throw).
func TestScriptXPath(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=a><p>one</p><p lang=x>two</p></div><ul><li>1<li>2<li>3</ul>`), "https://e.com/")
	for src, want := range map[string]string{
		`document.evaluate("count(//li)", document).numberValue`:                                                               "3",
		`document.evaluate("//P[2]", document, null, XPathResult.FIRST_ORDERED_NODE_TYPE).singleNodeValue.textContent`:         "two",
		`var r = document.evaluate("//li", document, null, 7); r.snapshotLength + ":" + r.snapshotItem(2).textContent`:         "3:3",
		`var r = document.evaluate("//p", document), a = [], n; while ((n = r.iterateNext())) a.push(n.textContent); a.join()`: "one,two",
		`document.evaluate("//@lang", document, null, 9).singleNodeValue.value`:                                                "x",
		`document.evaluate("string(1 div 3)", document).stringValue`:                                                           "0.333333",
		`new XPathEvaluator().createExpression("name(/*)").evaluate(document).stringValue`:                                     "html",
		`var r = document.evaluate("//p", document, null, 5); document.body.append("x"); r.invalidIteratorState`:               "true",
		`try { document.evaluate("[", document) } catch (e) { e.name + ": " + e.message }`:                                     "SyntaxError: Failed to execute 'evaluate' on 'Document': The string '[' is not a valid XPath expression.",
		`try { document.evaluate("//x:a", document) } catch (e) { e.name + ": " + e.message }`:                                 "NamespaceError: Failed to execute 'evaluate' on 'Document': The string '//x:a' contains unresolvable namespaces.",
		`try { document.evaluate("1", document, null, 4) } catch (e) { e.message }`:                                            "Failed to execute 'evaluate' on 'Document': The result is not a node set, and therefore cannot be converted to the desired type.",
		`try { document.evaluate("count(1)", document) } catch (e) { e.name + ": " + e.message }`:                              "SyntaxError: Failed to execute 'evaluate' on 'Document': Type conversion failed while evaluating the expression.",
		`try { document.evaluate("1", document).stringValue } catch (e) { e.message }`:                                         "Failed to read the 'stringValue' property from 'XPathResult': The result type is not a string.",
		`try { new XPathResult() } catch (e) { e.message }`:                                                                    "Failed to construct 'XPathResult': Illegal constructor",
		`document.evaluate("count(//h:li)", document, () => "http://www.w3.org/1999/xhtml").numberValue`:                       "3",
		`[document.evaluate.length, XPathExpression.prototype.evaluate.length, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE].join()`: "2,1,7",
	} {
		if got := eval(t, z, src); got != want {
			t.Errorf("%s\n got  %s\n want %s", src, got, want)
		}
	}
}
