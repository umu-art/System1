"""Structural edits on the author's graph. A definition is pinned in each instance."""
from copy import deepcopy
import json
import re


def instance(block):
    definition = block["metadata"].get("definition")
    return isinstance(definition, dict) and block["type"] in ("component", definition.get("name"))


def edges(meta):
    for key in ("next", "default", "onError", "onSucceeded", "onCanceled", "conflict", "invalid"):
        if isinstance(meta.get(key), str):
            yield meta, key
    for case in meta.get("cases", []):
        if isinstance(case, dict) and "next" in case:
            yield case, "next"
    for key in meta.get("on", {}):
        yield meta["on"], key


def field_slot(metadata, pointer):
    if not pointer.startswith("/"):
        raise ValueError(f"Expected JSON pointer: {pointer}")
    keys = [part.replace("~1", "/").replace("~0", "~") for part in pointer[1:].split("/")]
    node = metadata
    try:
        for part in keys[:-1]:
            node = node[int(part)] if isinstance(node, list) and part.isdecimal() else node[part]
        last = int(keys[-1]) if isinstance(node, list) and keys[-1].isdecimal() else keys[-1]
        if not isinstance(node, (list, dict)):
            raise TypeError()
        return node, last
    except (KeyError, IndexError, TypeError, ValueError) as error:
        raise ValueError(f"Invalid setting target {pointer}") from error


def children(block):
    meta = block["metadata"]
    definition = meta["definition"]
    nodes = deepcopy(definition["blocks"])
    by_id = {n["id"]: n for n in nodes}
    if len(by_id) != len(nodes) or definition["entry"] not in by_id:
        raise ValueError("Duplicate internal ID or unknown component entry")
    settings = definition.get("settings", {})
    if set(meta.get("settings", {})) - settings.keys():
        raise ValueError("Unknown component setting")
    for key, spec in settings.items():
        if spec["block"] not in by_id:
            raise ValueError(f"Unknown binding target {spec['block']}")
        parent, field = field_slot(by_id[spec["block"]]["metadata"], spec["field"])
        if key in meta.get("settings", {}):
            value = meta["settings"][key]
        elif "default" in spec:
            value = spec["default"]
        else:
            raise ValueError(f"Missing setting {key}")
        try:
            parent[field] = value
        except (IndexError, TypeError) as error:
            raise ValueError(f"Invalid binding {spec['field']}") from error
    return nodes


def result_ref(path, ids):
    for name in sorted(ids, key=len, reverse=True):
        prefix = name + ".result"
        if path == prefix or path.startswith(prefix + "."):
            return name, path[len(prefix):]
    return None


# Rewrite only the supported, statically identifiable step selections. Quoted CEL
# strings are tokens too: text that happens to say "steps.foo" stays literal.
TOKEN = re.compile(r"""(?P<string>"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')|(?P<step>(?<![.\w])steps\s*(?:\.\s*(?P<dot>[A-Za-z_]\w*)|\[\s*(?P<quoted>"[^"\\]*"|'[^'\\]*')\s*\])\s*\.\s*result\b)|(?P<dynamic>(?<![.\w])steps\b)""")


def rewrite_expr(source, rewrite):
    if not isinstance(source, str):
        return source

    def sub(match):
        if match["dynamic"]:
            raise ValueError("Extraction requires a named step result, for example steps.reply.result")
        if not match["step"]:
            return match[0]
        name = match["dot"] or match["quoted"][1:-1]
        return rewrite(name, True) or match[0]

    return TOKEN.sub(sub, source)


def rewrite_reads(block, ids, rewrite):
    def refs(node):
        if isinstance(node, list):
            for item in node:
                refs(item)
        if isinstance(node, dict):
            for key, value in node.items():
                if key == "ref" and isinstance(value, str) and (hit := result_ref(value, ids)):
                    name, suffix = hit
                    if target := rewrite(name, False):
                        node[key] = target + suffix
                elif key != "definition":
                    refs(value)

    meta = block["metadata"]
    refs(meta)
    for fields, names in [(meta, ["expect"]), *((row, ["value", "update", "match", "when", "min", "max"]) for row in meta.get("assign", [])),
                          *((row, ["expr"]) for row in meta.get("cases", [])), (meta.get("args", {}), list(meta.get("args", {})))]:
        for name in names:
            if name in fields:
                fields[name] = rewrite_expr(fields[name], rewrite)
    if meta.get("syntaxVersion", 2) == 2 and isinstance(meta.get("text"), str):
        # Complex brace-containing templates need the CEL parser to identify their boundary.
        def part(match):
            return "{{" + rewrite_expr(match[1], rewrite) + "}}"
        text, count = re.subn(r"\{\{([^{}]*)\}\}", part, meta["text"])
        if count != meta["text"].count("{{"):
            raise ValueError("Cannot safely extract a nested-brace template")
        meta["text"] = text


def extract(blocks, request):
    nodes = deepcopy(blocks)
    by_id = {n["id"]: n for n in nodes}
    selected = set(request.block_ids)
    name, call_id = request.name, request.instance_id
    if not selected or selected - by_id.keys() or call_id in by_id:
        raise ValueError("Select existing blocks and a fresh instance ID")
    inner = [n for n in nodes if n["id"] in selected]
    outer = [n for n in nodes if n["id"] not in selected]
    if any(n["metadata"].get("scope") == "entry" for n in inner):
        raise ValueError("Keep the workflow entry outside the component")
    entries = set()
    for n in outer:
        for parent, key in edges(n["metadata"]):
            if parent[key] in selected:
                entries.add(parent[key])
                parent[key] = call_id
    if len(entries) != 1:
        raise ValueError("The selection needs exactly one incoming entry")
    on = {}
    for n in inner:
        meta = n["metadata"]
        for parent, key in edges(meta):
            target = parent[key]
            if target not in selected:
                port = next((p for p, t in on.items() if t == target), None)
                if port is None:
                    port = "done" if not on else f"exit{len(on) + 1}"
                    on[port] = target
                parent[key] = "@" + port
    ports = list(on)
    for n in inner:
        # A primitive with optional next can normally finish the entire branch.
        if instance(n):
            for port in n["metadata"]["definition"]["ports"]:
                if port not in n["metadata"]["on"]:
                    n["metadata"]["on"][port] = "@finished"
                    if "finished" not in ports:
                        ports.append("finished")
        elif n["type"] not in ("condition", "wait_payment") and "next" not in n["metadata"]:
            n["metadata"]["next"] = "@finished"
            if "finished" not in ports:
                ports.append("finished")
    if not ports:
        raise ValueError("No component exits in selection")
    inputs, args, outputs, exported = {}, {}, {}, {}

    def imported(block_id, cel):
        if block_id in selected:
            return None
        alias = "from_" + str(list(by_id).index(block_id)) if block_id in by_id else None
        if alias is None:
            raise ValueError(f"Unknown step {block_id}")
        inputs[alias] = "any"
        # Branches may not have visited the source yet.
        source = "steps[" + json.dumps(block_id) + "]"
        args[alias] = f"{json.dumps(block_id)} in steps ? {source}.result : null"
        return "args." + alias

    def export(block_id, cel):
        if block_id not in selected:
            return None
        alias = exported.setdefault(block_id, "result_" + str(len(exported) + 1))
        quoted = json.dumps(block_id)
        outputs[alias] = f"{quoted} in steps ? steps[{quoted}].result : null"
        return (f"steps[{json.dumps(call_id)}]" if cel else call_id) + ".result." + alias

    for n in inner:
        rewrite_reads(n, by_id, imported)
    for n in outer:
        rewrite_reads(n, by_id, export)
    settings = {}
    for field in request.settings:
        if field.block not in selected or field.name in settings:
            raise ValueError("Invalid public setting")
        parent, key = field_slot(by_id[field.block]["metadata"], field.field)
        exists = key in parent if isinstance(parent, dict) else 0 <= key < len(parent)
        if not exists:
            raise ValueError(f"Missing internal setting {field.field}")
        settings[field.name] = dict(title=field.title, block=field.block, field=field.field, default=parent[key])
    definition = dict(name=name, version=request.version, description=request.description, entry=entries.pop(),
                      settings=settings, inputs=inputs, outputs=outputs, ports=ports, blocks=inner)
    call = dict(id=call_id, type=name, metadata=dict(definition=definition, args=args, on=on))
    result = []
    for node in nodes:
        if node["id"] not in selected:
            result.append(node)
        elif call not in result:
            result.append(call)
    return result
