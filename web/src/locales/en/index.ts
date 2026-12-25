import common from "./common.json";
import access from "./access.json";
import activity from "./activity.json";
import devices from "./devices.json";
import guide from "./guide.json";
import monitor from "./monitor.json";
import network from "./network.json";
import overview from "./overview.json";
import remote from "./remote.json";
import system from "./system.json";
import vm from "./vm.json";

/** English is the source language: its keys define what every other language must provide. */
export default {
  ...common,
  ...access,
  ...activity,
  ...devices,
  ...guide,
  ...monitor,
  ...network,
  ...overview,
  ...remote,
  ...system,
  ...vm,
};
