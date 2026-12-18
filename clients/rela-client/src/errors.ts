/** A field-level validation entry in a problem document. */
export interface ValidationError {
  source?: { pointer: string }
  code?: string
  field?: string
  fields?: string[]
  message?: string
  detail?: string
}

/** An RFC 9457 problem document as rela sends it. */
export interface ProblemDetail {
  type: string
  title: string
  status: number
  detail?: string
  instance?: string
  errors?: ValidationError[]
  conflicts?: Record<string, unknown>
  versions?: Record<string, unknown>
  correlation_id?: string
  [key: string]: unknown
}

/**
 * The base of every error the client throws.
 *
 * It holds the status, the problem body and the correlation id, and never the
 * request, its headers or a token, so it is safe to log.
 */
export class RelaError extends Error {
  readonly status: number
  readonly problem?: ProblemDetail
  readonly correlationId?: string

  constructor(message: string, status: number, problem?: ProblemDetail) {
    super(message)
    this.name = new.target.name
    this.status = status
    this.problem = problem
    this.correlationId = problem?.correlation_id
  }

  /** The problem code, the last path segment of `type` (`not_found`). */
  get code(): string | undefined {
    const type = this.problem?.type
    if (!type) return undefined
    return type.slice(type.lastIndexOf('/') + 1) || undefined
  }

  /** Field-level validation errors, [] when there are none. */
  get validationErrors(): ValidationError[] {
    return this.problem?.errors ?? []
  }

  toJSON(): Record<string, unknown> {
    return {
      name: this.name,
      message: this.message,
      status: this.status,
      code: this.code,
      problem: this.problem,
      correlationId: this.correlationId,
    }
  }
}

export class UnauthorizedError extends RelaError {}
export class ForbiddenError extends RelaError {}
export class NotFoundError extends RelaError {}
export class PreconditionFailedError extends RelaError {}
export class ValidationFailedError extends RelaError {}

/** The workspace is still being created; retry later. */
export class ProvisioningError extends RelaError {}

/** A JSON call got an HTML page, usually the identity proxy's sign-in page. */
export class SessionEndedError extends RelaError {}

/** No response: the network failed or the call was aborted. */
export class RelaNetworkError extends Error {
  readonly aborted: boolean

  constructor(message: string, aborted: boolean) {
    super(message)
    this.name = 'RelaNetworkError'
    this.aborted = aborted
  }
}

const byStatus: Record<number, typeof RelaError> = {
  401: UnauthorizedError,
  403: ForbiddenError,
  404: NotFoundError,
  412: PreconditionFailedError,
  422: ValidationFailedError,
}

function isProblem(body: unknown): body is ProblemDetail {
  return (
    typeof body === 'object' && body !== null && typeof (body as ProblemDetail).title === 'string'
  )
}

/** The sentence to show: the title, plus a detail that is not a JSON pointer. */
function messageOf(problem: ProblemDetail): string {
  const detail = problem.detail
  if (!detail || detail.startsWith('/')) return problem.title
  return `${problem.title}: ${detail}`
}

/** Builds the error for a failed response from its status and parsed body. */
export function errorFor(status: number, body: unknown): RelaError {
  const problem = isProblem(body) ? body : undefined
  if (status === 503 && problem && problem.type.endsWith('tenant_provisioning')) {
    return new ProvisioningError(messageOf(problem), status, problem)
  }
  const Cls = byStatus[status] ?? RelaError
  const message = problem ? messageOf(problem) : `HTTP ${status}`
  return new Cls(message, status, problem)
}
