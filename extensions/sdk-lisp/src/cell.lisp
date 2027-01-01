;;;; SPDX-License-Identifier: MIT
;;;; One physical reader across admissions. Only the member threads apply state, run hooks and answer requests.

(in-package #:pig)

(defconstant +cell-broadcast+ #x40000000)
(defconstant +cell-eof+ #xc0000000)
(defconstant +cell-id-mask+ #x3fffffff)
(defconstant +cell-max-backlog-frames+ 4096)
(defconstant +cell-max-backlog-bytes+ (* 16 1024 1024))
(defvar *cells* (make-hash-table :test 'equal))
(defvar *cells-lock* (sb-thread:make-mutex :name "pig cell routes"))

(defstruct (cell (:constructor make-cell (wire)))
  wire
  ;; A timeout shuts the socket down, never interrupts a thread inside an SBCL stream operation. UNSCHEDULE-TIMER joins a racing trigger before the next write or close.
  (timeout (sb-ext:make-timer (lambda () (conn-shutdown wire)) :thread t))
  (members (make-hash-table)) (through 0) (ahead (make-hash-table))
  (event-args (make-array 8 :initial-element nil)))

(defstruct (inbox (:constructor make-inbox ()))
  (queue (sb-thread:make-waitqueue)) (frames (make-array 32 :initial-element nil))
  (sizes (make-array 32 :initial-element 0))
  (head 0) (count 0) (bytes 0) (revision 0) owner ready (busy t) (tails 0) drained)

(defstruct (cell-update (:constructor make-cell-update (state page))) state page)

;; (group XOR ref) mod 8 selects a host-reserved physical slot. Keep the
;; generation after release so a delayed store cannot resurrect the body.
(defstruct event-slot group ref value)

(defun cell-store-event-args (conn ref value)
  (let* ((group (conn-group conn)) (slots (cell-event-args (conn-cell conn))) (i (mod (logxor group ref) 8)))
    (sb-thread:with-mutex (*cells-lock*)
      (let ((old (aref slots i)))
        (when (and (not (conn-closed conn)) (or (null old) (> ref (event-slot-ref old))))
          (setf (aref slots i) (make-event-slot :group group :ref ref :value value)))))))

(defun cell-load-event-args (cell group ref drop)
  (sb-thread:with-mutex (*cells-lock*)
    (let ((slot (aref (cell-event-args cell) (mod (logxor group ref) 8))))
      (when (and slot (= group (event-slot-group slot)) (= ref (event-slot-ref slot)) (event-slot-value slot))
        (multiple-value-prog1 (values (event-slot-value slot) t)
          (when drop (setf (event-slot-value slot) nil)))))))

(defun cell-release-event-args (cell group ref)
  (sb-thread:with-mutex (*cells-lock*)
    (let* ((slots (cell-event-args cell)) (i (mod (logxor group ref) 8)) (slot (aref slots i)))
      (cond ((or (null slot) (> ref (event-slot-ref slot)))
             (setf (aref slots i) (make-event-slot :group group :ref ref)))
            ((and (= ref (event-slot-ref slot)) (= group (event-slot-group slot)))
             (setf (event-slot-value slot) nil))))))

(defun cell-clear-group-event-args-locked (cell group)
  (unless (loop for member being the hash-values of (cell-members cell) thereis (= (conn-group member) group))
    (loop for slot across (cell-event-args cell)
          when (and slot (= group (event-slot-group slot))) do (setf (event-slot-value slot) nil))))

(defun claim-route (cell id)
  "Admissions are consecutive but factories can dial out of order. Keep only gaps, including routes that closed before dial. The caller holds *CELLS-LOCK*."
  (when (and (> id (cell-through cell)) (not (gethash id (cell-ahead cell))))
    (if (= id (1+ (cell-through cell)))
        (loop do (incf (cell-through cell)) while (remhash (1+ (cell-through cell)) (cell-ahead cell)))
        (setf (gethash id (cell-ahead cell)) t))
    t))

(declaim (ftype function serve-cell))

(defun connect-cell (path)
  (let* ((a (position #\: path :start 9)) (b (and a (position #\: path :start (1+ a))))
         (id (and a (parse-integer path :start 9 :end a)))
         (group (and b (parse-integer path :start (1+ a) :end b))))
    (unless (and b (< (1+ b) (length path)) (<= 1 id +cell-id-mask+) (<= 1 group +cell-id-mask+))
      (error "invalid packed cell address"))
    (let ((address (subseq path (1+ b))))
      (sb-thread:with-mutex (*cells-lock*)
        (let ((cell (gethash address *cells*)))
          (unless cell
            (setf cell (make-cell (connect-socket address)))
            (handler-case (sb-thread:make-thread #'serve-cell :name "pig cell reader" :arguments (list cell address))
              (error (e) (close-socket (cell-wire cell)) (error e)))
            (setf (gethash address *cells*) cell))
          (unless (claim-route cell id) (error "packed cell route ~D already admitted or retired" id))
          (setf (gethash id (cell-members cell))
                (%make-conn :cell cell :route id :group group :inbox (make-inbox))))))))

(defun cell-write (conn octets &optional eof)
  (let* ((cell (conn-cell conn)) (wire (cell-wire cell)) (timer (cell-timeout cell)))
    (sb-thread:with-mutex ((conn-write-lock wire))
      (when (or (conn-closed wire) (and (not eof) (conn-closed conn)))
        (error 'host-call-error :message "packed cell connection closed"))
      (handler-case
          (loop for start from 0 below (length octets) by 65536
                do (sb-ext:schedule-timer timer 5)
                   (unwind-protect (conn-write-all wire octets start (min (length octets) (+ start 65536)))
                     (sb-ext:unschedule-timer timer)))
        (error (e) (conn-shutdown wire) (error e))))))

(defun close-inbox (conn)
  (setf (conn-closed conn) t (inbox-owner (conn-inbox conn)) nil)
  (sb-thread:condition-broadcast (inbox-queue (conn-inbox conn))))

(defun cell-detach (conn local)
  (when (sb-thread:with-mutex (*cells-lock*)
          (when local
            ;; A retained context can outlive its serve loop. No consumer remains for frames queued after shutdown.
            (setf (inbox-frames (conn-inbox conn)) nil
                  (inbox-sizes (conn-inbox conn)) nil
                  (inbox-count (conn-inbox conn)) 0
                  (inbox-bytes (conn-inbox conn)) 0))
          (when (remhash (conn-route conn) (cell-members (conn-cell conn)))
            (cell-clear-group-event-args-locked (conn-cell conn) (conn-group conn))
            (close-inbox conn)
            local))
    (let ((header (make-array 8 :element-type '(unsigned-byte 8))))
      (put-u32 header 0 4)
      (put-u32 header 4 (logior +cell-eof+ (conn-route conn)))
      (ignore-errors (cell-write conn header t)))))

(defun cell-deliver (conn frame &optional (size 0))
  (let ((box (conn-inbox conn)))
    (sb-thread:with-mutex (*cells-lock*)
      (when (conn-closed conn) (return-from cell-deliver t))
      (let* ((frames (inbox-frames box))
             (sizes (inbox-sizes box))
             (cap (length frames))
             (count (inbox-count box)))
        (when (or (> (+ (inbox-bytes box) size) +cell-max-backlog-bytes+)
                  (and (= count cap) (>= cap +cell-max-backlog-frames+)))
          (return-from cell-deliver nil))
        (when (= count cap)
          (let* ((new-cap (min +cell-max-backlog-frames+ (* cap 2)))
                 (new-frames (make-array new-cap :initial-element nil))
                 (new-sizes (make-array new-cap :initial-element 0))
                 (head (inbox-head box)))
            (dotimes (i count)
              (let ((idx (mod (+ head i) cap)))
                (setf (svref new-frames i) (svref frames idx)
                      (svref new-sizes i) (svref sizes idx))))
            (setf (inbox-frames box) new-frames
                  (inbox-sizes box) new-sizes
                  (inbox-head box) 0
                  frames new-frames
                  sizes new-sizes
                  cap new-cap)))
        (let ((tail (mod (+ (inbox-head box) count) cap)))
          (setf (svref frames tail) frame
                (svref sizes tail) size)
          (incf (inbox-count box))
          (incf (inbox-bytes box) size)
          (sb-thread:condition-broadcast (inbox-queue box))
          t)))))

(defun cell-take (conn)
  ;; A consumer coming back for another frame has applied every state change and reserved every request it took. A tail can now reserve its own start ticket.
  (let ((box (conn-inbox conn)))
    (sb-thread:with-mutex (*cells-lock*)
      (setf (inbox-busy box) nil)
      (sb-thread:condition-broadcast (inbox-queue box))
      (loop while (zerop (inbox-count box))
            do (when (conn-closed conn) (return-from cell-take :eof))
               (sb-thread:condition-wait (inbox-queue box) *cells-lock*))
      (let ((frames (inbox-frames box))
            (sizes (inbox-sizes box))
            (head (inbox-head box)))
        (setf (inbox-busy box) t)
        (decf (inbox-count box))
        (decf (inbox-bytes box) (svref sizes head))
        (setf (svref sizes head) 0)
        (prog1 (shiftf (svref frames head) nil)
          (setf (inbox-head box) (mod (1+ head) (length frames))))))))

(defun publish-cell-state (cell group env &optional (wire-size 0))
  (let* ((args (jref env "notify" "args")) (revision (jget args "state_revision"))
         (state (jget args "state")) (pages (jget args "pages")) (members (jget args "members")))
    (unless (and (equal (jget env "type") "notify") (equal (jref env "notify" "method") "state_update")
                 (typep revision '(integer 1)) (simple-vector-p members)
                 (or (null state) (hash-table-p state)))
      (error "invalid cell state publication"))
    (loop for recipient across members for page = (jget recipient "page" 0)
          unless (and (typep page '(integer 0)) (or (zerop page) (and (simple-vector-p pages) (<= page (length pages)))))
            do (error "invalid cell state page"))
    (let ((per-member (floor wire-size (max 1 (length members)))))
      (loop for recipient across members for page = (jget recipient "page" 0)
            for conn = (sb-thread:with-mutex (*cells-lock*)
                         (let ((member (gethash (jget recipient "stream") (cell-members cell))))
                           (and member (inbox-owner (conn-inbox member)) member)))
            when (and conn (= group (conn-group conn)) (> revision (inbox-revision (conn-inbox conn))))
              do (setf (inbox-revision (conn-inbox conn)) revision)
                 (when (or state (plusp page))
                   (unless (cell-deliver conn (make-cell-update state (and (plusp page) (svref pages (1- page)))) per-member)
                     (diagnose "pig-sdk: cell route ~D backlog overflow~%" (conn-route conn))
                     (cell-detach conn t)))))))

(defun dispatch-cell-frame (cell conn id body)
  (handler-case
      (let ((env (decode-envelope body)))
        (unless (hash-table-p env) (error "invalid cell envelope"))
        (cond ((null conn) (publish-cell-state cell id env (length body)))
              ((equal (jget env "type") "ping")
               (let ((ping (jget env "ping")))
                 (unless (or (null ping) (eq ping :null) (hash-table-p ping))
                   (error "invalid cell ping"))
                 (handler-case
                     (send-frame conn (obj "type" "pong" "pong" (obj "nonce" (jget ping "nonce" ""))))
                   (host-call-error () nil))))
              ((not (cell-deliver conn env (length body)))
               (error "packed cell member backlog overflow"))))
    (error (e)
      ;; The frame boundary is intact. Only the addressed member or publication group failed.
      (diagnose "pig-sdk: cell ~A ~D: ~A~%" (if conn "route" "group") id e)
      (if conn (cell-detach conn t)
          (dolist (peer (sb-thread:with-mutex (*cells-lock*)
                          (loop for peer being the hash-values of (cell-members cell)
                                when (= (conn-group peer) id) collect peer)))
            (cell-detach peer t))))))

(defun read-cell (cell)
  (let ((wire (cell-wire cell)) (header (make-array 8 :element-type '(unsigned-byte 8))) scratch)
    (loop while (= (conn-read-exact wire header) 8)
          do (let* ((size (- (get-u32 header 0) 4)) (route (get-u32 header 4))
                    (kind (logand route +cell-eof+)) (id (logand route +cell-id-mask+)))
               (unless (and (plusp id) (<= 0 size +max-frame-size+) (eq (zerop size) (= kind +cell-eof+)))
                 (error "invalid cell frame size ~D route ~D" size route))
               (let ((conn (unless (= kind +cell-broadcast+)
                             (sb-thread:with-mutex (*cells-lock*)
                               (or (gethash id (cell-members cell))
                                   (when (= kind +cell-eof+) (claim-route cell id) nil))))))
                 (cond ((= kind +cell-eof+) (when conn (cell-detach conn nil)))
                       ((and (null conn) (/= kind +cell-broadcast+))
                        ;; A late reply cannot belong to any future generation.
                        (unless scratch (setf scratch (make-array 65536 :element-type '(unsigned-byte 8))))
                        (loop for n = (min size (length scratch)) while (plusp size)
                              do (unless (= n (conn-read-exact wire scratch n)) (return-from read-cell)) (decf size n)))
                       (t (let ((body (make-array size :element-type '(unsigned-byte 8))))
                            (unless (= size (conn-read-exact wire body)) (return))
                            (dispatch-cell-frame cell conn id body)))))))))

(defun serve-cell (cell address)
  (unwind-protect
       (handler-case (read-cell cell) (error (e) (diagnose "pig-sdk: cell reader: ~A~%" e)))
    (sb-thread:with-mutex (*cells-lock*)
      (remhash address *cells*)
      (loop for conn being the hash-values of (cell-members cell) do (close-inbox conn))
      (clrhash (cell-members cell))
      (fill (cell-event-args cell) nil))
    (let ((wire (cell-wire cell)))
      (conn-shutdown wire)
      (sb-thread:with-mutex ((conn-write-lock wire)) (close-socket wire)))))
