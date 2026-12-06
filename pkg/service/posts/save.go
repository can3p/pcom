package posts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/can3p/pcom/pkg/forms/validation"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/postops"
	"github.com/can3p/pcom/pkg/repo"
	"github.com/can3p/pcom/pkg/service"
	"github.com/can3p/pcom/pkg/service/graph"
	"github.com/google/uuid"
	"github.com/samber/lo"
)

// Action is what the author asked to do when saving.
type Action string

const (
	ActionSavePost  Action = "save_post"
	ActionMakeDraft Action = "make_draft"
	ActionPublish   Action = "publish"
	ActionDelete    Action = "delete"
	ActionAutosave  Action = "autosave"
	// ActionTakeOver writes a new post's scratch pad, or the post, whatever
	// its revision: the author chose this tab's text over another tab's. A
	// post keeps whether it is published.
	ActionTakeOver Action = "take_over"
	// ActionSaveCopy makes a new draft of the text and leaves the post
	// alone: the author keeps this tab's text without overwriting the other
	// tab's. Valid only with a PostID.
	ActionSaveCopy Action = "save_copy"
)

// PostConflict is the error of a save of a post that lost to another tab or
// device: the post changed at At since the tab last saw it. It is a
// service.ErrConflict.
type PostConflict struct {
	At time.Time
}

func (e *PostConflict) Error() string {
	return "this post was changed on another device or tab"
}

// Unwrap makes the conflict a service.ErrConflict.
func (e *PostConflict) Unwrap() error {
	return service.ErrConflict
}

// PostDeleted is the error of a save, or a load for editing, of the actor's
// own post that was deleted, on another device or tab, at At. It is a
// service.ErrNotFound, so it reads as one wherever it isn't asked for; only
// the author learns a post was deleted: anybody else gets the plain
// ErrNotFound.
type PostDeleted struct {
	At time.Time
}

func (e *PostDeleted) Error() string {
	return "this post was deleted on another device or tab"
}

// Unwrap makes the deletion a service.ErrNotFound.
func (e *PostDeleted) Unwrap() error {
	return service.ErrNotFound
}

// deletedOrNotFound is the error for the post the actor can't find: a
// *PostDeleted if it was the actor's and was deleted, ErrNotFound otherwise.
func deletedOrNotFound(ctx context.Context, store *repo.Store, actor *model.User, postID string) error {
	deleted, err := store.DeletedPost(ctx, postID, actor.ID)
	if errors.Is(err, repo.ErrNotFound) {
		return service.ErrNotFound
	} else if err != nil {
		return err
	}

	return &PostDeleted{At: deleted.DeletedAt}
}

// SaveInput is a post as the author submitted it.
type SaveInput struct {
	// PostID is the post to change, empty for a new one.
	PostID string
	// PromptID is the prompt a new post answers, if any.
	PromptID   string
	Subject    string
	URL        string
	Body       string
	Visibility model.PostVisibility
	Action     Action
	// NotifySubscribers says whether the save mails the post to the author's
	// email subscribers. Nil takes the default: yes on the save that
	// publishes the post, no on any other save, such as one that makes a
	// published post public. It counts only for a save the author asked for
	// (never an autosave) that leaves the post published and public, and a
	// post is mailed to its subscribers at most once.
	NotifySubscribers *bool
	// ScratchRevision is the revision of the author's scratch pad the form
	// last saw, 0 if it saw none. A save without a PostID goes to the pad
	// unless it saves the post as a draft or publishes it; a pad write or a
	// discard against another revision is a *ScratchConflict, and a post
	// made from the pad empties it only at this revision.
	ScratchRevision int
	// PostRevision is the revision of the post the form last saw. A save of
	// the post against another revision is a *PostConflict and writes
	// nothing, whatever the action, except ActionTakeOver, ActionSaveCopy
	// and ActionDelete. 0 writes whatever the revision is: the API replaces
	// a post as a whole.
	// A save of the actor's post that was deleted is a *PostDeleted, except
	// ActionSaveCopy, which makes the new draft all the same.
	PostRevision int
	// NoteIDs are the notes inserted into a new post that are not marked as
	// used yet, kept with its scratch pad. Empty entries and repeats are
	// dropped; each must be a uuid.
	NoteIDs []string
}

// Saved is what a save left behind. Post is nil after a delete and after a
// write of the scratch pad, which is Scratch.
type Saved struct {
	Post    *model.Post
	Scratch *model.PostScratch
	Created bool
	Deleted bool
}

// checkSave enforces the fields of a save and returns the message of every
// field that is wrong, by the field name Save reports in service.Invalid.
func (s *Service) checkSave(in SaveInput) map[string]string {
	errs := map[string]string{}

	if err := validation.ValidateMinMax("subject", in.Subject, 0, s.limits.PostSubjectMaxLength); err != nil {
		errs["subject"] = err.Error()
	}

	if err := validation.ValidateURL(in.URL); err != nil {
		errs["url"] = err.Error()
	}

	if err := validation.ValidateMinMax("body", in.Body, 0, s.limits.PostBodyMaxLength); err != nil {
		errs["body"] = err.Error()
	}

	action := in.Action

	if action == "" {
		action = ActionAutosave
	}

	if err := validation.ValidateEnum(action,
		[]Action{ActionSavePost, ActionMakeDraft, ActionPublish, ActionDelete, ActionAutosave, ActionTakeOver, ActionSaveCopy},
		[]string{"Save Post", "Make draft", "Publish"}); err != nil {
		errs["save_action"] = err.Error()
	} else if action == ActionSaveCopy && in.PostID == "" {
		errs["save_action"] = "Only a saved post can be copied to a new draft"
	}

	if err := validation.ValidateEnum(in.Visibility,
		[]model.PostVisibility{model.PostVisibilityDirectOnly, model.PostVisibilitySecondDegree, model.PostVisibilityPublic},
		[]string{"direct only", "their connections as well", "public"}); err != nil {
		errs["visibility"] = err.Error()
	}

	if _, ok := scratchNoteIDs(in.NoteIDs); !ok {
		errs["note_ids"] = "A note id is not valid"
	}

	return errs
}

// scratchNoteIDs is ids without empty entries and repeats, in their order,
// and whether each is a uuid.
func scratchNoteIDs(ids []string) ([]string, bool) {
	out := []string{}
	seen := map[string]bool{}

	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}

		parsed, err := uuid.Parse(id)
		if err != nil {
			return nil, false
		}

		if id = parsed.String(); !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}

	return out, true
}

// Save creates or changes the actor's post, or deletes it; a new post is
// kept in the author's scratch pad (see SaveInput.ScratchRevision) until it is
// saved as a draft or published. Publishing
// notifies the author's direct connections, and the asker of the prompt the
// post answers, in the same transaction; then, as SaveInput.NotifySubscribers
// decides, the author's email subscribers.
func (s *Service) Save(ctx context.Context, actor *model.User, in SaveInput) (*Saved, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}

	var saved *Saved

	err := s.store.Tx(ctx, func(tx *repo.Store) error {
		var err error
		saved, err = s.save(ctx, tx, actor, in)

		return err
	})
	if err != nil {
		return nil, err
	}

	return saved, nil
}

func (s *Service) save(ctx context.Context, tx *repo.Store, actor *model.User, in SaveInput) (*Saved, error) {
	action := in.Action

	if action == "" {
		action = ActionAutosave
	}

	var existing *model.Post

	if in.PostID != "" {
		var err error

		existing, err = tx.OwnPost(ctx, in.PostID, actor.ID)
		if errors.Is(err, repo.ErrNotFound) {
			existing = nil
			err = deletedOrNotFound(ctx, tx, actor, in.PostID)

			// the text of the actor's deleted post can still be kept as a
			// new draft
			if _, deleted := errors.AsType[*PostDeleted](err); deleted && action == ActionSaveCopy {
				err = nil
			}
		}

		if err != nil {
			return nil, err
		}
	}

	// the post is looked up first, so a stranger learns nothing from the
	// validation of what they sent
	errs := s.checkSave(in)

	for _, field := range []string{"subject", "url", "body", "save_action", "visibility", "note_ids"} {
		if msg, ok := errs[field]; ok {
			return nil, service.Invalid(field, msg)
		}
	}

	// a copy is a new draft; the post was looked up only to check it is
	// the actor's, or was
	copying := action == ActionSaveCopy
	if copying {
		existing = nil
	}

	if existing == nil && !copying && action != ActionSavePost && action != ActionPublish {
		return s.saveScratch(ctx, tx, actor, in, action)
	}

	if in.Action == ActionDelete {
		if err := tx.DeletePost(ctx, existing); err != nil {
			return nil, err
		}

		return &Saved{Deleted: true}, nil
	}

	prompt, err := s.promptOf(ctx, tx, actor, existing, in.PromptID)
	if err != nil {
		return nil, err
	}

	post := &model.Post{
		Subject:          lo.EmptyableToPtr(strings.TrimSpace(in.Subject)),
		Body:             strings.TrimSpace(in.Body),
		UserID:           actor.ID,
		VisibilityRadius: in.Visibility,
	}

	if url := strings.TrimSpace(in.URL); url != "" {
		storedURL, err := tx.StoreURL(ctx, url)
		if err != nil {
			return nil, err
		}

		post.URLID = new(storedURL.ID)
		// the relation is at hand, so the mails don't need to load it
		post.URL = storedURL
	}

	publishing := false

	if existing == nil {
		postID, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}

		post.ID = postID.String()

		if action == ActionPublish {
			// not null value means a published post
			post.PublishedAt = new(time.Now())
			publishing = true
		}

		if err := tx.InsertPost(ctx, post); err != nil {
			return nil, err
		}

		if prompt != nil {
			prompt.Prompt.PostID = new(post.ID)

			if err := tx.UpdatePrompt(ctx, prompt.Prompt); err != nil {
				return nil, err
			}
		}

		var promptID string
		if prompt != nil {
			promptID = prompt.Prompt.ID
		}

		if !copying {
			if err := promoteScratch(ctx, tx, actor, promptID, in.ScratchRevision, post.ID); err != nil {
				return nil, err
			}
		}
	} else {
		post.ID = existing.ID
		// the update writes every column, so the post stays marked as mailed
		post.SubscribersMailedAt = existing.SubscribersMailedAt

		switch action {
		case ActionMakeDraft:
			post.PublishedAt = nil
		case ActionPublish:
			// publishing a published post is a plain save: it keeps its
			// date and doesn't notify anybody again
			if existing.PublishedAt != nil {
				post.PublishedAt = existing.PublishedAt
			} else {
				post.PublishedAt = new(time.Now())
				publishing = true
			}
		default:
			post.PublishedAt = existing.PublishedAt
		}

		if err := updatePost(ctx, tx, post, existing, in, action); err != nil {
			return nil, err
		}
	}

	if publishing {
		if err := s.notifyPublished(ctx, tx, actor, post, prompt); err != nil {
			return nil, err
		}
	}

	if s.subscribers != nil && notifySubscribers(action, publishing, in.NotifySubscribers) {
		// NotifyPost skips a post that isn't public and published, a post
		// already mailed and an author without subscribers
		if err := s.subscribers.NotifyPost(ctx, tx, actor, post); err != nil {
			return nil, err
		}
	}

	return &Saved{Post: post, Created: existing == nil}, nil
}

// updatePost writes the post if it is still at the revision the tab saw, as
// SaveInput.PostRevision says, or a *PostConflict.
func updatePost(ctx context.Context, tx *repo.Store, post, existing *model.Post, in SaveInput, action Action) error {
	if action == ActionTakeOver || in.PostRevision == 0 {
		return tx.UpdatePost(ctx, post)
	}

	written, err := tx.UpdatePostAt(ctx, post, in.PostRevision)
	if err != nil {
		return err
	} else if !written {
		return &PostConflict{At: lo.FromPtr(existing.UpdatedAt)}
	}

	return nil
}

// notifySubscribers decides whether a save mails the post to the author's
// email subscribers, as SaveInput.NotifySubscribers describes. An autosave
// never does: the form autosaves while the author is still choosing.
func notifySubscribers(action Action, publishing bool, asked *bool) bool {
	if action == ActionAutosave {
		return false
	}

	if asked != nil {
		return *asked
	}

	return publishing
}

// Subscribers is what a save needs of the email subscriptions service
// (*subscriptions.Service).
type Subscribers interface {
	Subscribable(author *model.User) bool
	ActiveCount(ctx context.Context, tx *repo.Store, authorID string) (int, error)
	NotifyPost(ctx context.Context, tx *repo.Store, author *model.User, post *model.Post) error
}

// WithSubscriptions lets saves mail posts to the author's email subscribers;
// without it nobody can subscribe to an author as far as this service knows.
func WithSubscriptions(subs Subscribers) Option {
	return func(s *Service) { s.subscribers = subs }
}

// SubscriberReach is what the post form tells the author about their email
// subscribers.
type SubscriberReach struct {
	// Subscribable is whether readers may subscribe to the author; the
	// Public option then names Count.
	Subscribable bool
	// Count is how many confirmed subscribers the author has.
	Count int
	// CanNotify is whether the form offers to mail the post to them: the
	// author can be subscribed to, has subscribers, and the post was never
	// mailed to them.
	CanNotify bool
	// NotifyByDefault is whether the offer starts checked: it does for a
	// post that isn't published yet, as its publish mails it by default.
	NotifyByDefault bool
}

// SubscriberReach tells the actor about their email subscribers for the form
// of post, nil for a new post. Nobody can subscribe to an anonymous actor.
func (s *Service) SubscriberReach(ctx context.Context, actor *model.User, post *model.Post) (*SubscriberReach, error) {
	reach := &SubscriberReach{NotifyByDefault: post == nil || post.PublishedAt == nil}

	if s.subscribers == nil || !s.subscribers.Subscribable(actor) {
		return reach, nil
	}

	reach.Subscribable = true

	count, err := s.subscribers.ActiveCount(ctx, s.store, actor.ID)
	if err != nil {
		return nil, err
	}

	reach.Count = count
	reach.CanNotify = count > 0 && (post == nil || post.SubscribersMailedAt == nil)

	return reach, nil
}

// promptOf finds the prompt a post answers: the one being answered by a new
// post, or the one an existing post is linked to.
func (s *Service) promptOf(ctx context.Context, tx *repo.Store, actor *model.User, existing *model.Post, promptID string) (*postops.PostPrompt, error) {
	if existing != nil {
		return promptByPost(ctx, tx, existing.ID)
	}

	if promptID == "" {
		return nil, nil
	}

	return promptForRecipient(ctx, tx, actor.ID, promptID)
}

// notifyPublished tells the asker of the prompt the post answers, if they may
// read it, then every direct connection of the author (through the job that
// enqueues their mails).
func (s *Service) notifyPublished(ctx context.Context, tx *repo.Store, actor *model.User, post *model.Post, prompt *postops.PostPrompt) error {
	if prompt != nil && prompt.Prompt.DismissedAt == nil {
		dbPrompt := prompt.Prompt

		dbPrompt.PostID = new(post.ID)
		dbPrompt.DismissedAt = new(time.Now())

		if err := tx.UpdatePrompt(ctx, dbPrompt); err != nil {
			return err
		}

		radius, err := graph.RadiusBetween(ctx, tx, prompt.Author.ID, post.UserID)
		if err != nil {
			return err
		}

		// the mail names the post, so an asker who may not read it is not
		// told
		if postops.CanSeePost(post, radius) {
			if err := tx.Enqueue(ctx, s.jobs, PromptAnswerMailArgs{PostID: post.ID}); err != nil {
				return err
			}
		}
	}

	// the connections are told by the job, which loads them when it runs
	return tx.Enqueue(ctx, s.jobs, PublishedArgs{PostID: post.ID})
}

// EditView is a post as the edit page shows it.
type EditView struct {
	// Post has its author, stats and linked URL loaded.
	Post   *model.Post
	Prompt *postops.PostPrompt
}

// ForEdit loads the actor's post for the edit page: ErrNotFound if there is
// no such post (a *PostDeleted if it was the actor's and was deleted),
// ErrForbidden if it is somebody else's.
func (s *Service) ForEdit(ctx context.Context, actor *model.User, postID string) (*EditView, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}

	post, err := s.store.PostForEdit(ctx, postID)
	if errors.Is(err, repo.ErrNotFound) {
		return nil, deletedOrNotFound(ctx, s.store, actor, postID)
	} else if err != nil {
		return nil, err
	}

	if err := s.CheckEdit(ctx, actor, post); err != nil {
		return nil, err
	}

	prompt, err := promptByPost(ctx, s.store, post.ID)
	if err != nil {
		return nil, err
	}

	return &EditView{Post: post, Prompt: prompt}, nil
}

// CheckEdit reports whether the actor may edit the post: only its author may,
// as postops.GetPostCapabilities says. Anybody else gets ErrForbidden.
func (s *Service) CheckEdit(ctx context.Context, actor *model.User, post *model.Post) error {
	if err := requireActor(actor); err != nil {
		return err
	}

	radius, err := graph.RadiusBetween(ctx, s.store, actor.ID, post.UserID)
	if err != nil {
		return err
	}

	if !postops.GetPostCapabilities(post, radius).CanEdit {
		return service.ErrForbidden
	}

	return nil
}

// Delete removes the actor's post, draft or published. Somebody else's post
// is not found.
func (s *Service) Delete(ctx context.Context, actor *model.User, postID string) error {
	return s.deleteOwn(ctx, actor, postID, false)
}

// DeleteDraft removes the actor's post if it is still a draft. What the
// author sees when there is no such draft is the database's own words, as it
// always was.
func (s *Service) DeleteDraft(ctx context.Context, actor *model.User, postID string) error {
	err := s.deleteOwn(ctx, actor, postID, true)
	if errors.Is(err, service.ErrNotFound) {
		return service.Invalid("postId", "sql: no rows in result set")
	}

	return err
}

func (s *Service) deleteOwn(ctx context.Context, actor *model.User, postID string, draftOnly bool) error {
	if err := requireActor(actor); err != nil {
		return err
	}

	return s.store.Tx(ctx, func(tx *repo.Store) error {
		// only the author is allowed to delete a post, anybody else
		// should not even learn that the post exists
		post, err := tx.OwnPostForUpdate(ctx, postID, actor.ID, draftOnly)
		if errors.Is(err, repo.ErrNotFound) {
			return service.ErrNotFound
		} else if err != nil {
			return err
		}

		return tx.DeletePost(ctx, post)
	})
}
