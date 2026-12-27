// VirtualParameter: Temperature (°C string, vendor-agnostic across TR-098 / TR-181)
function toCelsius(path, raw) {
  let f = parseFloat(raw);
  if (isNaN(f)) return "";
  if (
    path.indexOf("X_CT-COM_") !== -1 ||
    path.indexOf("X_CMCC_EponInterfaceConfig") !== -1 ||
    path.indexOf("X_CMCC_GponInterfaceConfig") !== -1 ||
    path.indexOf("X_CU_") !== -1
  ) {
    if (f > 22000) f = f / 1000;
    else if (f >= 5120) f = f / 256;
    else if (Math.abs(f) > 150) f = f / 100;
  } else if (path.indexOf(".X_") !== -1 && f >= 5120 && f <= 22000) {
    f = f / 256;
  } else {
    if (Math.abs(f) > 1000) f = f / 1000;
    else if (Math.abs(f) > 150) f = f / 100;
  }
  if (f < -20 || f > 125) return "";
  return f.toFixed(1);
}

let out = "";
for (const pattern of ["InternetGatewayDevice.WANDevice.*.*.*", "InternetGatewayDevice.WANDevice.*.*.*.*"]) {
  if (out !== "") break;
  const leaves = declare(pattern, {value: 1});
  for (const p of leaves) {
    if (!p.value || p.value[0] === undefined || p.value[0] === "") continue;
    const leaf = p.path.split(".").pop().toLowerCase();
    if (leaf === "transceivertemperature" || leaf === "temperature" || leaf === "optictemperature") {
      out = toCelsius(p.path, p.value[0]);
      if (out !== "") break;
    }
  }
}

if (out === "") {
  const deep = declare("InternetGatewayDevice.WANDevice.*.X_HW_DEBUG.SMP.OPTIC.Temperature", {value: 1});
  if (deep.size && deep.value[0] !== undefined) out = toCelsius(deep.path, deep.value[0]);
}

if (out === "") {
  const tr181 = declare("Device.Optical.Interface.*.TransceiverTemperature", {value: 1});
  for (const p of tr181) {
    if (p.value && p.value[0] !== undefined && p.value[0] !== "") {
      out = toCelsius(p.path, p.value[0]);
      if (out !== "") break;
    }
  }
}

return {writable: false, value: [out, "xsd:string"]};
