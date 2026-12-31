# giga-simple-habit-tracker

A personal journal of what one person actually did, and the statistics drawn from it.

## People

**Owner**:
The one person whose life an instance records.
_Avoid_: User, account, member

**Agent**:
The AI assistant that logs and reads on the Owner's behalf.
_Avoid_: Bot, Claude, AI

## Journal

**Entry**:
One thing the Owner did on a given day: a Session, a Meal or a Night. It records a fact, never an intention.
_Avoid_: Log, event, record, check-in

**Session**:
An Entry for time spent on an Activity, with a duration when it is known.
_Avoid_: Workout, practice, occurrence

**Day**:
The date an Entry belongs to. A Day ends at 4 a.m., so a snack at 1 a.m. belongs to the evening before.
_Avoid_: Date, calendar day

**Activity**:
Something the Owner devotes Sessions to, such as sport, music, reading, films, video games or social life. It is measured in time, in number of times or in number of days. The Owner defines the list. Meals are not an Activity.
_Avoid_: Habit, category, type

**Subject**:
What a Session was about within its Activity: running for sport, guitar for music, the title of a book, a film or a game. Reused from one Session to the next, so that its time adds up. *Dune* the book and *Dune* the film are two Subjects.
_Avoid_: Tag, label, sub-activity, detail

**Meal**:
An Entry for something eaten: its Slot, its Menu and, when known, its Estimated calories.
_Avoid_: Food, dish

**Night**:
An Entry for how the Owner slept, as they tell it: bedtime, wake time and Quality, as far as known. It belongs to the Day of waking up, and there is one per Day.
_Avoid_: Sleep session, nap

**Quality**:
What the Owner thought of a Night: good, average or bad.
_Avoid_: Score, rating

**Outing**:
A Session of the social life Activity: something done with other people. Its Subject is the kind, such as a bar or a family dinner. A film seen with friends is an Outing and a Session of films.
_Avoid_: Event, social activity

**Sick day**:
A Day the Owner says they were ill. Its Session, in the activity of that name, has the illness as its Subject. Two illnesses on one Day are one Sick day.
_Avoid_: Symptom, health record

**Slot**:
The place of a Meal in the day: breakfast, lunch, dinner or snack.
_Avoid_: Meal type, time

**Menu**:
What was eaten in a Meal, in the Owner's words.
_Avoid_: Ingredients, food list

**Tag**:
A quality of a Meal, such as vegetarian or restaurant. The Owner defines the list and what each Tag means; the Agent deduces which ones apply.
_Avoid_: Label, category, diet

**Estimated calories**:
The energy of a Meal as worked out by the Agent from its Menu. Always an approximation.
_Avoid_: Calories (alone), nutrition facts

**Breakdown**:
The Agent's working behind the Estimated calories, food by food, kept so that the Owner can check it.
_Avoid_: Details, macros

## Statistics

**Usual pace**:
The Owner's own average over the previous periods (four weeks, three months or one year), taken at the same stage: on a Thursday, from Monday to Thursday. It is a point of reference, not a target.
_Avoid_: Goal, objective, target, streak

**Review**:
What a year was made of, next to the year before at the same date.
_Avoid_: Report, dashboard, KPIs

**Whole day**:
For a Tag, a Day that is over and has at least two Meals, all of them carrying it: a vegetarian Day. A tag such as restaurant is rather counted in Days with at least one such Meal.
_Avoid_: Perfect day, complete day

**Counted day**:
A Day that is over and has at least two Meals carrying Estimated calories. Only Counted days enter the calorie average.
_Avoid_: Complete day, valid day
