import {
  Instance,
  Mode,
  Value,
  parseBytes,
  type CfxIntegerValue,
  type CfxValue,
} from "@nathansan/cfx";

const config = parseBytes("port = 8080\n", Mode.CONF);
const root: CfxValue = config.root;
const integer: CfxIntegerValue = Value.integer(1n);
const exact: bigint = integer.value;
const table: CfxValue = Value.table({ a: Value.string("x") });

function narrow(value: CfxValue): bigint | null {
  return value.kind === "integer" ? value.value : null;
}

const instance = new Instance({ requestedAbiVersion: 2n });
const document = instance.parseSyntaxBytes("a = 1\n", Mode.CFX);
document.replaceScalar(["a"], Value.integer(2n));
document.setAssertion(["a"], "int", 0n);
document.removeArrayElement(["list"], 0n);
document.close();

void root;
void exact;
void table;
void narrow;
void config;

// @ts-expect-error unknown modes are rejected
parseBytes("x", "YAML");
// @ts-expect-error integer values require bigint or number
Value.integer("1");
// @ts-expect-error boolean values require a boolean
Value.boolean(1);
// @ts-expect-error lookup paths must be strings
config.lookup(1);
// @ts-expect-error unknown limit fields are rejected
parseBytes("x", Mode.CONF, { unknownLimit: 1 });
