import { createRouterClient, ORPCError, type RouterClient } from "@orpc/server";
import { createContext, type ClientOptions, type Context } from "./context";
import { domains } from "./domains";
import { instances } from "./instances";
import { shell } from "./shell";

export { ORPCError };
export { createContext } from "./context";
export type { AuthContext, ClientOptions, Context } from "./context";

const sdkRouter = { instances, domains, shell };
type SdkClient = RouterClient<typeof sdkRouter>;

export class CfFs {
  static readonly Error = ORPCError;
  readonly context: Context;
  readonly instances: SdkClient["instances"];
  readonly domains: SdkClient["domains"];
  readonly shell: SdkClient["shell"];

  constructor(options: ClientOptions) {
    this.context = createContext(options);
    const client = createRouterClient(sdkRouter, { context: this.context });
    this.instances = client.instances;
    this.domains = client.domains;
    this.shell = client.shell;
  }
}

export declare namespace CfFs {
  export type Options = ClientOptions;
  export type Instance = Awaited<
    ReturnType<SdkClient["instances"]["list"]>
  >[number];
  export type Mount = Awaited<
    ReturnType<SdkClient["shell"]["findmnt"]>
  >[number];
  export type LsEntry = Awaited<ReturnType<SdkClient["shell"]["ls"]>>[number];
  export type Share = Awaited<
    ReturnType<SdkClient["shell"]["share"]["list"]>
  >[number];
}

export default CfFs;
