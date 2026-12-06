export class SuperBlockError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

export class ConflictError extends SuperBlockError {}
export class InvalidConfigError extends SuperBlockError {}
export class InternalError extends SuperBlockError {}

const classes = [ConflictError, InvalidConfigError, InternalError];

export function rethrow(err: unknown): never {
  if (err instanceof Error) {
    for (const cls of classes) {
      if (err.name === cls.name) throw new cls(err.message);
    }
  }
  throw err;
}
