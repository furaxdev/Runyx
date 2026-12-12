import { checkout } from "../cloud/lib/handlers";

export function POST(req: Request): Promise<Response> {
  return checkout(req, process.env);
}
