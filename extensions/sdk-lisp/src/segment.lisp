;;;; SPDX-License-Identifier: MIT
;;;; The lead owns the flight and its reply. Each handler owns a fresh context and one private view of the payload.

(in-package #:pig)

(defconstant +segment-handler-limit+ (floor internal-time-units-per-second 50)
  "A handler that ran this long, 20 ms, ends the segment. Meanwhile the user or the run may have changed the thinking level, the model, the tools, the queue or the abort state, and only a new request brings the next handler the host's current state.")
(defconstant +segment-reply-limit+ (ash 1 20)
  "A handler whose encoded reply has this many octets ends the segment, so only the last handler can make the segment's reply too large to frame, and the error belongs to it.")
(defvar *segment-clock* #'get-internal-real-time "The monotonic clock. Tests replace it.")

(defstruct (segment (:constructor make-segment (lead flight event data &aux (effects (cell-effects (conn-cell lead))))))
  lead flight event data effects (reply (obj "taken" 0)) frame)

(defun join-segment (segment stream index)
  "Wait for earlier frames on the member's lane, never for work on the physical reader. Reserve the invocation and its shutdown guard together."
  (let* ((lead (segment-lead segment)) (flight (segment-flight segment)) (signal (request-signal flight))
         (conn (sb-thread:with-mutex (*cells-lock*) (gethash stream (cell-members (conn-cell lead)))))
         (box (and conn (conn-inbox conn))))
    (unless (and box (= (conn-group conn) (conn-group lead))) (return-from join-segment))
    (let ((unsubscribe (abort-signal-subscribe signal (lambda ()
                                                       (sb-thread:with-mutex (*cells-lock*)
                                                         (sb-thread:condition-broadcast (inbox-queue box)))))))
      (unwind-protect
           (sb-thread:with-mutex (*cells-lock*)
             (loop while (and (inbox-owner box) (not (abort-signal-set-p signal))
                              (or (inbox-busy box) (plusp (inbox-count box))))
                   do (sb-thread:condition-wait (inbox-queue box) *cells-lock*))
             (let ((ext (inbox-owner box)))
               (when (and ext (inbox-ready box) (not (conn-closed lead)) (not (abort-signal-set-p signal))
                          (sb-thread:with-mutex ((extension-loaded-lock ext)) (extension-loaded ext)))
                 (let* ((id (format nil "s~D:~A:~D" (conn-route lead) (request-id flight) index))
                        (request (make-request id (make-abort-signal))))
                   (incf (inbox-tails box))
                   (setf (request-ticket request) (reserve-ticket ext) (request-segment request) :tail)
                   (sb-thread:with-mutex ((extension-state-lock ext)) (setf (gethash id (extension-active ext)) request))
                   (values ext request)))))
        (funcall unsubscribe)))))

(defun finish-segment-handler (ext request failed)
  (let ((conn (extension-conn ext)) (id (request-id request)))
    (sb-thread:with-mutex ((conn-write-lock conn))
      (sb-thread:with-mutex ((extension-state-lock ext))
        (finish-parent ext request)
        (when (eq request (gethash id (extension-active ext))) (remhash id (extension-active ext))))
      (unless (conn-closed conn)
        (when failed (promote-segment conn request))
        (when (eq (request-segment request) :promoted) (report-locked conn id "completed" "segment")))
      (or (conn-closed conn) (member (request-segment request) '(:effect :promoted))))))

(defun segment-images (images)
  "Normalize ImageContent before passing it to another callback. A malformed result goes back to the ordinary host decoder."
  (when (or (consp images) (and (vectorp images) (not (stringp images))))
    (map 'simple-vector
         (lambda (image)
           (let ((data (jget image "data")) (mime (jget image "mimeType")))
             (unless (and (stringp data) (stringp mime)) (return-from segment-images nil))
             (obj "type" "image" "data" (copy-seq data) "mimeType" (copy-seq mime))))
         images)))

(defun advance-input (segment result)
  (let* ((reply (segment-reply segment)) (action (jget result "action")) (prior (jget reply "result"))
         (text (jget result "text")) (images (jget result "images")))
    (cond ((equal action "continue") t)
          ((equal action "handled") (setf (gethash "result" reply) result) nil)
          (t (let* ((replace (not (member images '(nil :null))))
                    (normalized (and replace (segment-images images))))
               (unless (and (equal action "transform") (stringp text) (or (not replace) normalized))
                 (when prior (setf (gethash "prefix" reply) prior))
                 (setf (gethash "result" reply) result)
                 (return-from advance-input nil))
               ;; An omitted images member keeps the last replacement, including an explicit empty array. Empty arrays are absent from the event, not from the transform.
               (let* ((data (segment-data segment)) (text (copy-seq text))
                      (transform (obj "action" "transform" "text" text))
                      (current (or normalized (jget prior "images"))))
                 (when current (setf (gethash "images" transform) current))
                 (setf (gethash "result" reply) transform (gethash "text" data) text)
                 (when replace
                   (let ((next (obj "type" (jget data "type") "text" text)))
                     (when (plusp (length normalized)) (setf (gethash "images" next) normalized))
                     (setf (gethash "source" next) (jget data "source"))
                     (when (jget data "streamingBehavior") (setf (gethash "streamingBehavior" next) (jget data "streamingBehavior")))
                     (setf (segment-data segment) next)))
                 t))))))

;; An edit of any other option, or to another kind of value, goes to the host before the next handler runs: the host checks it and names the handler that made it.
(defun folded-option-p (name value)
  "Whether the host stores an edit of the option NAME to VALUE as it stands."
  (flet ((strings-p (v) (and (vectorp v) (not (stringp v)) (every #'stringp v)))
         (map-of-p (check v) (and (hash-table-p v) (loop for member being the hash-values of v always (funcall check member)))))
    (cond ((member name '("customPrompt" "forceSystemPrompt" "appendSystemPrompt") :test #'equal) (stringp value))
          ((member name '("selectedTools" "promptGuidelines") :test #'equal) (strings-p value))
          ((equal name "toolSnippets") (map-of-p #'stringp value))
          ((equal name "toolGuidelines") (map-of-p #'strings-p value)))))

(defun fold-prompt-options (received options)
  "Whether every option that OPTIONS holds different from RECEIVED is one the host stores as it stands."
  (flet ((same-p (name)
           (multiple-value-bind (was had) (gethash name received)
             (multiple-value-bind (now has) (gethash name options)
               (or (and had has (equal (to-json was) (to-json now)))
                   (and has (folded-option-p name now)))))))
    (and (loop for name being the hash-keys of received always (same-p name))
         (loop for name being the hash-keys of options always (same-p name)))))

(defun fold-hook (segment reply)
  "Carry what a handler left of the event, its decoded REPLY, to the next handler of the segment, as Pi's one event object does (runner.ts emitToolCall, emitBeforeAgentStart, emitBoundary). True when it could. A returned value ends the segment: the runner reads each handler's own. So does every trace a turn_end handler leaves, because the host projects a new context from its entries and applies its message edits."
  (let ((event (segment-event segment)) (data (segment-data segment)))
    (flet ((none-p (name) (member (jget reply name) '(nil :null))))
      (cond ((equal event "tool_call")
             (when (and (none-p "_pigToolCallResult") (not (nth-value 1 (gethash "_pigToolCallEventInput" reply))))
               (setf (gethash "input" data) (jget reply "_pigToolCallInput"))
               t))
            ((equal event "turn_end") nil)
            ((none-p "_pigPromptResult")
             (let ((options (jget reply "_pigPromptOptions")))
               (when (and (hash-table-p options) (fold-prompt-options (normalize-prompt-options (jget data "systemPromptOptions")) options))
                 (setf (gethash "systemPromptOptions" data) options)
                 t)))))))

(defun merge-hook-replies (prior reply)
  "The reply that stands for every handler so far, as if one had made all the edits."
  (when prior
    (maphash (lambda (name value) (unless (nth-value 1 (gethash name reply)) (setf (gethash name reply) value))) prior))
  reply)

(defun encode-segment (segment failure)
  (response-octets (segment-lead segment) (request-id (segment-flight segment)) (segment-reply segment) failure))

(defun invoke-segment-handler (segment ext request handler-id last)
  (let* ((*handling-extension* ext) (reply (segment-reply segment)) (event (segment-event segment))
         (input (equal event "input")) (hooked (member event '("before_agent_start" "tool_call" "turn_end") :test #'equal)) (prior (jget reply "result"))
         (signal (request-signal (segment-flight segment))) (abort (request-abort (segment-flight segment))) (tail (eq (request-segment request) :tail))
         (box (conn-inbox (extension-conn ext))) (started (unless last (funcall *segment-clock*))) (size 0)
         (unsubscribe (abort-signal-subscribe signal (lambda ()
                                                      (cancel-request ext (request-id request) (abort-signal-reason signal) nil request))))
         ;; Pi awaits every tool_call handler through the run's abort: it is the signal of this handler and of every later one, and ends nothing.
         (unsubscribe-abort (abort-signal-subscribe abort (lambda ()
                                                            (cancel-request ext (request-id request) (abort-signal-reason abort) t request))))
         more effect failure)
    (unwind-protect
         (progn
           (ticket-begin (shiftf (request-ticket request) nil))
           (unless (and tail (or (abort-signal-set-p signal) (extension-shutdown ext)))
             (incf (gethash "taken" reply))
             (handler-case
                 (multiple-value-bind (result err quiet)
                     (run-event-handler ext (make-ctx ext request)
                                        (obj "event" event "handler_id" handler-id "args" (clone-stream-value (segment-data segment) t))
                                        (and prior t))
                   (setf failure err
                         more (cond ((and input err) nil)
                                    ((or quiet (member result '(nil :null))) t)
                                    (input (setf size (length (encode-json result))) (advance-input segment result))
                                    ;; Decode the reply apart from the values the handler may have kept.
                                    (hooked (let* ((octets (encode-json result)) (own (decode-json octets)))
                                              (setf size (length octets))
                                              (prog1 (and (not err) (fold-hook segment own))
                                                (setf (gethash "result" reply) (merge-hook-replies prior own)))))
                                    (t (setf (gethash "result" reply) result) nil))))
               (serious-condition (c) (setf failure (condition-message c))))
             (when (and failure input prior) (remhash "result" reply) (setf (gethash "prefix" reply) prior))
             (when (>= size +segment-reply-limit+) (setf more nil))
             ;; Encode non-foldable values while the handler still owns failures, before sending its completion fence.
             (when (or last failure (not more))
               (handler-case (setf (segment-frame segment) (encode-segment segment failure))
                 (error (e)
                   (setf failure (condition-message e))
                   (remhash "result" reply)
                   ;; The reply cannot be sent: leave what the handlers before this one replied.
                   (when prior (setf (gethash (if input "prefix" "result") reply) prior))
                   (setf (segment-frame segment) (encode-segment segment failure)))))))
      (unwind-protect (setf effect (finish-segment-handler ext request failure))
        (funcall unsubscribe)
        (funcall unsubscribe-abort)
        (when tail
          (sb-thread:with-mutex (*cells-lock*)
            (when (and (zerop (decf (inbox-tails box))) (inbox-drained box))
              (sb-thread:signal-semaphore (inbox-drained box)))))))
    ;; A call or notification of any member of the cell may have changed host state too: a late registration, an event bus listener, a thread.
    (and more (not last) (not failure) (not effect) (= (segment-effects segment) (cell-effects (conn-cell (segment-lead segment))))
         (< (- (funcall *segment-clock*) started) +segment-handler-limit+)
         (not (abort-signal-set-p signal)))))

(defun handle-segment (ext ctx req)
  (let* ((flight (ctx-request ctx)) (id (request-id flight)) (steps (jget req "segment"))
         (segment (make-segment (extension-conn ext) flight (jget req "event") (or (jget req "args") (obj))))
         (lead (make-request id (make-abort-signal))))
    (when (jget req "_stream_error")
      (return-from handle-segment (respond ext id (obj "taken" 1) (jget req "_stream_error"))))
    ;; Only the flight remains cancellable across the entire prefix. A retained handler context must not observe a later member's cancellation.
    (setf (request-ticket lead) (request-ticket flight) (request-segment lead) :lead)
    (when (invoke-segment-handler segment ext lead (jget req "handler_id") nil)
      (loop for step across steps for index from 1
            do (multiple-value-bind (member request) (join-segment segment (svref step 0) index)
                 (unless (and member (invoke-segment-handler segment member request (svref step 1) (= index (length steps))))
                   (return)))))
    (respond-frame ext id (or (segment-frame segment) (encode-segment segment nil)))))
