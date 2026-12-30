import { keepalive } from "../../cloud/lib/handlers";

export function GET(req: Request): Promise<Response> {
  return keepalive(req, process.env);
}
