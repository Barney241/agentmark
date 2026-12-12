interface PaginationProps {
  page: number
  totalPages: number
  onPageChange: (page: number) => void
}

export function Pagination({ page, totalPages, onPageChange }: PaginationProps) {
  return (
    <div className="pagination">
      <span className="pagination__link" onClick={() => page > 1 && onPageChange(page - 1)}>
        ‹ Prev
      </span>
      <span className="pagination__current">
        Page {page} of {totalPages}
      </span>
      <span className="pagination__link" onClick={() => page < totalPages && onPageChange(page + 1)}>
        Next ›
      </span>
    </div>
  )
}
