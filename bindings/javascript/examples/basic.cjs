"use strict";

const { Mode, parseBytes } = require("@nathansan/cfx");

const config = parseBytes("port = 8080\n", Mode.CONF);
try {
  const port = config.lookup("port");
  if (port.kind !== "string") {
    throw new Error("port is not a string");
  }
  console.log(port.value);
} finally {
  config.close();
}
