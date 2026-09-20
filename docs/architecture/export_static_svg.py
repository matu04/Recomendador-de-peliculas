#!/usr/bin/env python3
"""Extrae de architecture-diagram.html (generado por Archify) el SVG del diagrama
como archivo independiente, con los estilos que necesita, en tema claro.

Solo transforma la salida de Archify: no dibuja nada por su cuenta. Uso:
    python3 export_static_svg.py architecture-diagram.html architecture-diagram.svg
"""
import re
import sys


def split_rules(css):
    """Divide un CSS en reglas de primer nivel respetando llaves anidadas (@media)."""
    rules, depth, start = [], 0, 0
    for i, ch in enumerate(css):
        if ch == "{":
            depth += 1
        elif ch == "}":
            depth -= 1
            if depth == 0:
                rules.append(css[start : i + 1].strip())
                start = i + 1
    return rules


def main(src, dst):
    html = open(src, encoding="utf8").read()
    start = html.index("<svg viewBox")
    svg = html[start : html.index("</svg>", start) + 6]

    classes = set()
    for match in re.finditer(r'class="([^"]+)"', svg):
        classes.update(match.group(1).split())

    # Los estilos del diagrama están en el bloque que define las clases de los nodos.
    css = next(
        block
        for block in re.findall(r"<style[^>]*>(.*?)</style>", html, re.S)
        if ".c-backend" in block
    )
    css = re.sub(r"/\*.*?\*/", "", css, flags=re.S)  # los comentarios traen "<html>"
    rules = [r for r in split_rules(css) if not r.startswith("@")]

    # Variables del tema claro: base del bloque ":root" y luego el bloque claro.
    variables = {}
    for rule in rules:
        selector = " ".join(rule.split("{", 1)[0].split())
        if selector in (':root, [data-theme="dark"]', '[data-theme="light"]'):
            body = rule.split("{", 1)[1].rsplit("}", 1)[0]
            variables.update(re.findall(r"(--[\w-]+)\s*:\s*([^;]+);", body))

    def resolve(text):
        return re.sub(r"var\((--[\w-]+)\)", lambda m: variables[m.group(1)].strip(), text)

    # Se conservan solo las reglas de clase del diagrama, con los valores ya resueltos:
    # los visores que no son un navegador (previsualizadores, conversores) no
    # entienden var() ni los selectores por atributo.
    keep = []
    for rule in rules:
        selector = rule.split("{", 1)[0]
        if "[data-" in selector or ":root" in selector or "#" in selector:
            continue
        if any("." + c in selector for c in classes):
            keep.append(resolve(rule))

    svg = svg.replace("<svg ", '<svg xmlns="http://www.w3.org/2000/svg" ', 1)
    # La cuadrícula de fondo es decoración del visor; se reemplaza por el color de fondo.
    view = re.search(r'viewBox="0 0 (\d+) (\d+)"', svg)
    background = f'<rect width="{view.group(1)}" height="{view.group(2)}" fill="{variables["--bg"].strip()}" />'
    svg = re.sub(r'<rect width="100%" height="100%" fill="url\(#grid\)" />', background, svg)
    style = "<style><![CDATA[" + "\n".join(keep) + "]]></style>"
    svg = re.sub(r"(<svg[^>]*>)", lambda m: m.group(1) + style, svg, count=1)
    open(dst, "w", encoding="utf8").write('<?xml version="1.0" encoding="UTF-8"?>\n' + svg + "\n")


if __name__ == "__main__":
    main(*sys.argv[1:3])
